// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type workCounts struct{ agents, jobs, monitors int }

type workKind string

const (
	workAgents   workKind = "Agents"
	workJobs     workKind = "Jobs"
	workMonitors workKind = "Monitors"
)

// The counters stay right-aligned even between turns. A negative x only draws.
func (c *chat) activityLine(x int) (string, workKind) {
	box := c.inputSurface()
	width := box.Width - box.Left - box.Right

	left, shortcut := "", ""
	if c.cancel != nil {
		left = c.activityLabel()
	}

	if c.ibisShortcut() {
		shortcut = menuHint("↓ Toki", width)
	}

	if c.runningWork == (workCounts{}) {
		return columns(left, shortcut, width), ""
	}

	reserve := 0
	if left != "" {
		reserve = ansi.StringWidth(left) + 2
	}

	for _, compact := range []bool{false, true} {
		var (
			parts []string
			kinds []workKind
		)

		add := func(kind workKind, n int, color lipgloss.ANSIColor) {
			if n == 0 {
				return
			}

			label := fmt.Sprintf("%s %d", kind, n)
			if compact {
				label = fmt.Sprintf("%s:%d", kind[:1], n)
			}

			parts = append(parts, ink(color, label))
			kinds = append(kinds, kind)
		}
		add(workAgents, c.runningWork.agents, violet)
		add(workJobs, c.runningWork.jobs, cyan)
		add(workMonitors, c.runningWork.monitors, gold)

		sep := " · "
		if compact {
			sep = " "
		}

		right := strings.Join(parts, sep)

		space := width - ansi.StringWidth(right)
		if !compact && space < reserve {
			continue
		}

		if space < 0 || left != "" && space < 4 {
			return left, ""
		}

		if shortcut != "" && space >= reserve+3+ansi.StringWidth(shortcut) {
			right = shortcut + "   " + right
		}

		var hit workKind

		pos := box.Left + space
		for i, part := range parts {
			end := pos + ansi.StringWidth(part)
			if x >= pos && x < end {
				hit = kinds[i]
			}

			pos = end + ansi.StringWidth(sep)
		}

		if space < 4 {
			return strings.Repeat(" ", space) + right, hit
		}

		return columns(left, right, width), hit
	}

	return left, ""
}

func (c *chat) activityHit(x, y int) workKind {
	if c.runningWork == (workCounts{}) || c.activityRows() == 0 || c.activeOverlay() != noOverlay || c.modelPanel() {
		return ""
	}

	if y != c.height-c.statusRows()-c.hintRows()-c.editorRows()-c.ibisRows()-1 {
		return ""
	}

	_, kind := c.activityLine(x)

	return kind
}

func (c *chat) openRunning(kind workKind) tea.Cmd {
	agents := kind == workAgents

	list := c.taskList(agents)
	if len(list) == 1 {
		return c.openWork(agents)
	}

	for _, j := range list {
		if j.Ended.IsZero() && !j.Stopped && !j.Failed && !j.Matched && (j.Match != "") == (kind == workMonitors) {
			return c.showWork(c.newWorkPanel(agents, j.ID))
		}
	}

	return c.openWork(agents)
}
