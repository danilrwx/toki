// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/terminal"
)

const statuslineFooterRows = 4

var statuslineGroups = [3]string{"Left", "Right", "Disabled"}

var statuslineLabels = map[config.Widget]struct{ name, help string }{
	config.WidgetModel:     {"Model", "Active model"},
	config.WidgetEffort:    {"Reasoning", "Reasoning level for the active model"},
	config.WidgetGit:       {"Git", "Current branch and linked worktree"},
	config.WidgetContext:   {"Context", "Context window usage and capacity"},
	config.WidgetCost:      {"Cost", "Estimated session cost"},
	config.WidgetLimits:    {"Limits", "Remaining subscription limits"},
	config.WidgetUsage:     {"Usage", "Session input, cached and output tokens"},
	config.WidgetCWD:       {"Directory", "Current project path"},
	config.WidgetCache:     {"Cache", "Cache hit rate for the last measured request"},
	config.WidgetFresh:     {"Fresh input", "Uncached input tokens for the last measured request"},
	config.WidgetDuration:  {"Duration", "Elapsed time for the current operation"},
	config.WidgetGitDiff:   {"Git diff", "Lines added and removed since HEAD"},
	config.WidgetGitDirty:  {"Git dirty", "Changed paths, including untracked files"},
	config.WidgetQueue:     {"Queue", "Pending steering and queued messages"},
	config.WidgetTurnCost:  {"Turn cost", "Estimated cost of the last reply"},
	config.WidgetGitSync:   {"Git sync", "Commits ahead of and behind the local upstream ref"},
	config.WidgetSpeed:     {"Speed", "Output tokens per second over the last turn"},
	config.WidgetSession:   {"Session", "Session title or fallback ID"},
	config.WidgetSessionID: {"Session ID", "Short session ID"},
}

// Headers use index -1. Drawing and mouse input share the same scrolled grid.
type statuslineCell struct{ group, index, x, y, width int }

func (e *statuslineEditor) cells(width, height int) []statuslineCell {
	wide := width >= 48
	cells := make([]statuslineCell, 0, len(statuslineLabels)+3)
	y, focus := 0, 0

	for group, items := range e.groups {
		x, w := 0, width
		if wide && group != statusDisabled {
			w = width / 2
			if group == statusRight {
				x = w
			}
		}

		cells = append(cells, statuslineCell{group, -1, x, y, w})

		n := len(items)
		if wide && group == statusDisabled {
			n = (n + 1) / 2
			w = width / 2
		}

		for i := range items {
			row := y + 1 + i%n
			if group == e.group && i == e.index {
				focus = row
			}

			cells = append(cells, statuslineCell{group, i, x + i/n*w, row, w})
		}

		if wide && group == statusLeft {
			continue
		}

		if wide && group == statusRight {
			n = max(n, len(e.groups[statusLeft]))
		}

		y += n + 2
	}

	offset := min(max(0, focus-height/2), max(0, y-1-height))
	for i := range cells {
		cells[i].y -= offset
	}

	return cells
}

func (e *statuslineEditor) cellText(cell statuslineCell) string {
	if cell.index < 0 {
		name := statuslineGroups[cell.group]
		return terminal.Accent.Render(" "+name+" ") + terminal.Dim.Render(strings.Repeat("─", max(0, cell.width-len(name)-4)))
	}

	item := e.groups[cell.group][cell.index]

	label := "[ ] " + statuslineLabels[item.widget].name
	if item.enabled {
		label = "[x] " + statuslineLabels[item.widget].name
		if cell.group == statusDisabled {
			label += " → Left"
		}
	}

	if cell.group == e.group && cell.index == e.index {
		return panelSelection(label, true)
	}

	if !item.enabled {
		label = terminal.Dim.Render(label)
	}

	return panelSelection(label, false)
}

// Keep the preview at full terminal width, outside the widget grid.
func (c *chat) statuslineGrid() (width, height, left, top int) {
	width, height = c.width, c.height-statuslineFooterRows
	if c.height >= 18 && c.width >= 48 {
		return width - 4, height - 2, 2, 1
	}

	return width, height, 0, 0
}

func (c *chat) statuslineView() string {
	e := c.statuslineEdit
	width, body, _, top := c.statuslineGrid()

	rows := make([]string, body+1)
	for _, cell := range e.cells(width, body) {
		if cell.y < 0 || cell.y >= body {
			continue
		}

		row := rows[cell.y]
		rows[cell.y] = row + strings.Repeat(" ", max(0, cell.x-ansi.StringWidth(row))) + ansi.Truncate(e.cellText(cell), cell.width, "…")
	}

	selected := e.groups[e.group][e.index]

	help := statuslineLabels[selected.widget].help
	// The footer can drop widgets to fit. Always show the selected value here.
	if selected.enabled {
		help = singleLine(c.statusWidget(selected.widget).full) + " · " + help
	}

	help = statuslineGroups[e.group] + " · " + help
	if e.problem != "" {
		help = e.problem
	}

	rows[body] = " " + help

	keys, actions := " Space Toggle · ←→ Side · Shift+↑↓ Reorder · ↑↓ Select · Tab Group", " Enter Save · Esc Cancel · R Defaults"
	if c.width < ansi.StringWidth(keys) {
		keys, actions = " Space Toggle · ←→ Side · Shift+↑↓ Move", " Enter Save · Esc Cancel · Tab Group · R Reset"
	}

	if c.width < 40 {
		keys, actions = " Space · ←→ · Shift+↑↓ · Tab", " Enter Save · Esc Back · R Reset"
	}

	if c.look != nil {
		actions = " Enter Apply · Esc Back · R Reset"
	}

	preview := c.status()
	if preview == "" {
		preview = terminal.Dim.Render(" No visible widgets")
	}

	var grid string
	if top != 0 {
		grid = panelScreen("Configure status line", rows, keys, c.width, c.height-2)
	} else {
		rows[body] = ansi.Truncate(rows[body], width, "…")
		grid = strings.Join(rows, "\n") + "\n" + menuHint(keys, width)
	}

	return grid + "\n" + menuHint(actions, c.width) + "\n" + ansi.Truncate(preview, c.width, "…")
}

func (c *chat) statuslineMouse(m tea.MouseMsg) tea.Cmd {
	if !c.view.MouseWheelEnabled || m.Action != tea.MouseActionPress {
		return nil
	}

	switch m.Button {
	case tea.MouseButtonWheelUp:
		return c.statuslineKey("up")
	case tea.MouseButtonWheelDown:
		return c.statuslineKey("down")
	case tea.MouseButtonLeft:
		e := c.statuslineEdit

		width, body, left, top := c.statuslineGrid()
		m.X -= left

		m.Y -= top
		if m.Y >= body || m.Y < 0 {
			return nil
		}

		for _, cell := range e.cells(width, body) {
			if cell.index >= 0 && m.Y == cell.y && m.X >= cell.x && m.X < cell.x+cell.width {
				e.focus(cell.group, cell.index)

				if m.X >= cell.x+3 && m.X < cell.x+6 {
					return c.statuslineKey(" ")
				}

				break
			}
		}
	}

	return nil
}
