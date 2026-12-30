// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/terminal"
)

// The demo uses a separate viewport and textarea. In particular it must never
// replace real transcript button coordinates or share the editor's viewport.
func (c *chat) appearancePreview(group string, w, h int) []string {
	e := c.look
	d := chat{ansiSurface: c.ansiSurface, cfg: e.cfg, agent: c.agent, git: c.git, screenSize: screenSize{width: w, height: max(12, c.height)}, transcript: transcript{view: viewport.New(w, h), expanded: e.cfg.UI.ShowBash, toolDetails: e.cfg.UI.ShowBash && e.cfg.UI.Appearance.DetailedTools}}
	d.applyAppearance()

	u := agent.Usage{Input: 5120, Cached: 4900, Output: 133, Complete: true, CacheKnown: true, CostKnown: true, Cost: 0.00142, Requests: 1}
	sample := agent.ReplyStats{Elapsed: 3 * time.Second, Request: u, Turn: u}
	focus := 0

	if e.current && len(c.thread) > 0 {
		d.thread = slices.Clone(c.thread[max(0, len(c.thread)-20):])
		for i := range d.thread {
			d.thread[i].columns = 0
			d.thread[i].buttons = nil
			d.thread[i].formatted = nil
		}

		focus = len(d.thread) - 1
	} else {
		d.thread = []entry{
			promptEntry("Handle empty input.", 0),
			{calls: []string{"$ for file in *.go; do go test ./...; done"}, tools: toolSummary{done: 1, elapsed: 420 * time.Millisecond}},
			{text: "The guard passes all 12 tests.\n\n```go\nfunc empty(s string) bool {\n    return len(s) == 0\n}\n```"},
			replyEntry(sample),
		}

		switch group {
		case "Tools":
			focus = 1

			if !d.expanded {
				d.thread[1].calls = []string{"$ git status"}
			}

			d.thread = slices.Insert(d.thread, 2, entry{
				mcp: true, calls: []string{"mcp__wiki__wiki_search"},
				arguments: safeToolArguments(`{"query":"empty input"}`),
				tools:     toolSummary{done: 1, elapsed: 1200 * time.Millisecond},
			})
		case "Agent replies", "Code blocks":
			focus = 2
		case "Turn stats":
			focus = 3
		}
	}

	d.reflow()
	lines := strings.Split(d.content, "\n")

	start := d.thread[focus].row
	if group == "Notifications" {
		margin := noticeMargin(w, d.appearance)
		start = len(lines)

		if n := e.cfg.UI.Notifications.Enabled; n == nil || *n {
			label := "Task completed · 18s"
			if d.appearance.Emoji {
				label = "🔔 " + label
			}

			lines = append(lines, label)
		}

		if !d.appearance.HideResume {
			lines = append(lines, margin+"· Resumed")
		}

		if !d.appearance.HideDraft {
			lines = append(lines, margin+"· Draft restored · not sent")
		}

		if !d.appearance.HideCacheAlerts {
			lines = append(lines, margin+"! Cache miss · 95.7% → 0%")
		}

		if !d.appearance.HideRefresh {
			lines = append(lines, "  Cache refresh missed · stopped")
		}
	}

	d.operation = answering

	d.live.Request = u

	lines = append(lines, "")
	if group == "Activity" {
		lines = append(lines, d.inputLine(d.answerLabel(3*time.Second)))
	}

	d.editor = textarea.New()
	d.editor.MaxWidth = 0
	d.editor.MaxHeight = 0
	d.editor.ShowLineNumbers = false
	d.editor.FocusedStyle = textarea.Style{Prompt: terminal.Marker}
	d.editor.BlurredStyle = d.editor.FocusedStyle
	d.editor.SetWidth(w)
	d.editor.SetValue("Add a regression test.")
	d.layout()

	lines = append(lines, strings.Split(d.editorView(), "\n")...)
	if d.statusRows() > 0 {
		lines = append(lines, d.status())
	}

	if group == "Input" || group == "Activity" || group == "Status line" {
		start = len(lines) - h + 1
	}

	start = max(0, min(max(0, len(lines)-h), start-1))
	first := max(0, min(start+e.scroll, len(lines)-h))

	return lines[first:min(len(lines), first+h)]
}

type appearanceGrid struct {
	width, height, left, count, top int
	split                           bool
	rows                            []int
}

func (c *chat) appearanceGrid(rows []appearanceRow) appearanceGrid {
	e := c.look
	w, h := panelSize(c.width, c.height)

	g := appearanceGrid{width: w, height: h, left: w, count: h - 2, top: 2}
	switch {
	case e.previewOnly:
		g.count = 0
	case w >= 88:
		g.split = true
		g.left = min(38, w/2)
		g.count = h - 2
	case h >= 13 && w >= 48:
		g.count = (h - 2) / 2
		g.top = h - g.count
	}

	g.count = max(0, g.count)
	// Negative indices are section headings; clicks focus their first option.
	selected := 0

	for i, r := range rows {
		if i == 0 || r.group != rows[i-1].group {
			g.rows = append(g.rows, -i-1)
		}

		if i == e.selected {
			selected = len(g.rows)
		}

		g.rows = append(g.rows, i)
	}

	first := max(0, min(selected-g.count/2, len(g.rows)-g.count))
	g.rows = g.rows[first:min(len(g.rows), first+g.count)]

	return g
}

func (c *chat) appearanceView() string {
	e := c.look
	rows := e.rows()
	g := c.appearanceGrid(rows)

	group := "General"
	if len(rows) > 0 {
		group = rows[e.selected].group
	}

	title := "Appearance · " + group
	if e.profiles {
		title = "Profiles · " + strings.Join(config.ProfileNames, " / ")
	}

	if e.searching || e.query != "" {
		title = "Appearance / " + e.query
		if e.searching {
			title += "▏"
		}
	}

	if e.hex != "" {
		title = "Custom color · " + e.hex + "▏"
	}

	if e.problem != "" {
		title = e.problem
	}

	body := make([]string, g.height)

	previewW, previewH := g.width, g.top-2
	if g.split {
		previewW = g.width - g.left - 3
		previewH = g.height - 2
	} else if e.previewOnly {
		previewH = g.height - 1
	}

	label := "Preview · Demo"
	if e.current {
		label = "Preview · Chat"
	}

	if e.profiles {
		demo := chat{cfg: e.cfg}
		label += " · " + demo.keymapHelp()
	}

	if previewH > 0 {
		body[0] = terminal.Marker.Render(label)
		for i, line := range c.appearancePreview(group, previewW, previewH) {
			body[i+1] = ansi.Truncate(line, previewW, "…")
		}
	}

	if !e.previewOnly {
		controls := make([]string, g.count+1)

		controls[0] = columns(terminal.Marker.Render("Customize"), terminal.Dim.Render(fmt.Sprintf("%d/%d", min(len(rows), e.selected+1), len(rows))), g.left)
		if len(rows) == 0 && len(controls) > 1 {
			controls[1] = "No matches"
		}

		for i, index := range g.rows {
			if index < 0 {
				name := rows[-index-1].group
				controls[i+1] = terminal.Marker.Render(" "+name+" ") + terminal.Dim.Render(strings.Repeat("─", max(0, g.left-2-ansi.StringWidth(name))))

				continue
			}

			r := rows[index]
			name := r.label

			value := r.value
			if value == "on" {
				value = ink(green, "● On")
			} else if value == "off" {
				value = terminal.Dim.Render("○ Off")
			} else if r.color != nil && value != "auto" {
				value = terminal.ColorSample(value, e.cfg.Palette) + " " + value
			}

			controls[i+1] = columns(panelSelection(name, index == e.selected), value, g.left)
		}

		for i, line := range controls {
			if g.split {
				line = ansi.Truncate(line, g.left, "…")
				body[i] = line + strings.Repeat(" ", g.left-ansi.StringWidth(line)) + terminal.Dim.Render(" │ ") + body[i]
			} else {
				body[g.top-2+i] = line
			}
		}

		help := "R Reset · P Demo/chat · PgUp/PgDn Scroll preview · V Full preview"

		if e.profiles {
			demo := chat{cfg: e.cfg}
			help = demo.queueShortcutHint()
		} else if group == "Status line" {
			help = "Enter Configure widgets · Apply here, then Ctrl+S to save"
		} else if len(rows) > 0 && rows[e.selected].color != nil {
			help = "Enter Custom #RRGGBB · ←→ Palette · R Reset"
		} else if e.cfg.NoColor {
			help = "Colors disabled by NO_COLOR or --no-color"
		} else if e.cfg.Palette == nil {
			help = "Choose a named theme for background colors · / Search · Tab Section"
		}

		body[len(body)-1] = terminal.Dim.Render(help)
	}

	hint := "↑↓ Move · ←→ Change · Ctrl+S Save · Esc Cancel · / Search · Tab Section · V Preview"
	if c.width < 65 {
		hint = "Ctrl+S Save · Esc Back · V Preview · / Search"
	}

	if e.profiles {
		hint = "↑↓ Move · ←→ Change · Enter Save · Esc Cancel · R Reset · V Preview"
	}

	if e.previewOnly {
		hint = "V Back · PgUp/PgDn Scroll · P Demo/chat"
	} else if e.hex != "" || e.searching {
		hint = "Enter Apply · Esc Back"
	}

	return panelScreen(title, body, hint, c.width, c.height)
}

func (c *chat) appearanceMouse(m tea.MouseMsg) {
	e := c.look
	if !c.view.MouseWheelEnabled || e.hex != "" || e.searching || m.Action != tea.MouseActionPress {
		return
	}

	rows := e.rows()
	g := c.appearanceGrid(rows)
	x := m.X - (c.width-g.width)/2

	preview := e.previewOnly || g.split && x > g.left || !g.split && m.Y < g.top-1
	switch m.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		step := 1
		if m.Button == tea.MouseButtonWheelUp {
			step = -1
		}

		if preview {
			e.scroll += step * 2
		} else {
			e.move(rows, step)
		}
	case tea.MouseButtonLeft:
		i := m.Y - g.top
		if preview || i < 0 || i >= len(g.rows) || x < 0 || x >= g.left {
			return
		}

		index := g.rows[i]

		e.scroll = 0
		if index < 0 {
			e.selected = -index - 1
			return
		}

		e.selected = index
		if x >= g.left-10 {
			c.changeAppearance(rows[index], 1)
		}
	}
}
