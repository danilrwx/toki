// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

type toolPanel struct {
	calls    []agent.ToolRecord
	selected int
	expanded bool
	notice   string
}

func (c *chat) openTools() {
	calls := c.agent.Session().ToolRecords()
	if len(calls) == 0 {
		c.add("No recorded tool results")
		return
	}

	c.statsPanel = &statsPanel{tools: &toolPanel{calls: calls}, period: -1}
}

func (c *chat) toolKey(key string) tea.Cmd {
	p := c.statsPanel
	t := p.tools
	t.notice = ""

	switch key {
	case "esc", "q", "ctrl+c":
		if key == "esc" && t.expanded {
			t.expanded = false
			p.offset = 0
		} else {
			c.statsPanel = nil
		}
	case "enter", " ":
		t.expanded = !t.expanded
		p.offset = 0
	case "up", "down", "pgup", "pgdown", "ctrl+d", "ctrl+u":
		step := 1
		if key == "ctrl+d" || key == "ctrl+u" {
			step = max(1, (c.height-2)/2)
		} else if strings.HasPrefix(key, "pg") {
			step = max(1, c.height-3)
		}

		if key == "ctrl+u" || strings.HasSuffix(key, "up") {
			step = -step
		}

		if t.expanded {
			last := max(0, len(t.outputLines(c.width))-c.height+2)
			p.offset = max(0, min(last, min(last, p.offset)+step))
		} else {
			t.selected = max(0, min(len(t.calls)-1, t.selected+step))
		}
	case "c", "o":
		if !t.expanded {
			return nil
		}

		call := t.calls[t.selected]

		text := call.Command
		if key == "o" {
			text = call.Output
		}

		if text == "" || agent.PossibleSecret(text) {
			t.notice = "Nothing to copy or possible secret"
			return nil
		}

		return c.copyClipboard(strings.Map(terminal.Clean, text), true)
	}

	return nil
}

func toolLabel(call agent.ToolRecord) string {
	label := singleLine(call.Name)
	if call.Finished != nil {
		mark := "✓ "
		if !call.Finished.Success {
			mark = "✗ "
		}

		label = mark + label + " · " + call.Finished.Elapsed.Round(time.Millisecond).String()
	}

	if call.Command != "" && !agent.PossibleSecret(call.Command) {
		label += " · " + singleLine(call.Command)
	}

	return label
}

func (t *toolPanel) outputLines(width int) []string {
	text := t.calls[t.selected].Output
	if agent.PossibleSecret(text) {
		text = "Possible secret · output hidden"
	}

	return strings.Split(ansi.Hardwrap(terminal.ExpandTabs(strings.Map(terminal.Clean, text)), max(1, width), true), "\n")
}

func (t *toolPanel) view(width, height, offset int) string {
	rows := make([]string, height)
	rows[0] = "Tools · newest first"

	rows[height-1] = "↑↓ Select · Ctrl+D/U Half page · Enter Inspect · Esc Close"
	if !t.expanded {
		n := min(len(t.calls), height-2)

		start := max(0, min(t.selected-n/2, len(t.calls)-n))
		for i, call := range t.calls[start : start+n] {
			text := toolLabel(call)
			if start+i == t.selected {
				rows[i+1] = terminal.Accent.Render("❯ " + text)
			} else {
				rows[i+1] = "  " + text
			}
		}
	} else {
		call := t.calls[t.selected]
		rows[0] = toolLabel(call)

		lines := t.outputLines(width)
		start := min(offset, max(0, len(lines)-height+2))
		copy(rows[1:height-1], lines[start:])
		rows[height-1] = "↑↓ Scroll · Ctrl+D/U Half page · C Copy command · O Copy output · Esc Back"
	}

	if t.notice != "" {
		rows[height-1] = t.notice
	}

	for i, row := range rows {
		rows[i] = ansi.Truncate(row, width, "…")
	}

	return strings.Join(rows, "\n")
}
