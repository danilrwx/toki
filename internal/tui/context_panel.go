// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

type contextPanel struct {
	tab           int
	report, cache string
	turns         []string
	expanded      bool
}

func (c *chat) openContext(arg string) {
	d := &contextPanel{tab: map[string]int{"usage": 1, "cache": 2, "turns": 3}[arg], report: c.contextReport(), cache: c.cacheReport()}

	c.statsPanel = &statsPanel{card: c.statusSnapshot(), contextPanel: d}
	if d.tab == 3 {
		c.loadTurns()
	}
}

func (c *chat) contextKey(key string) {
	p := c.statsPanel
	d := p.contextPanel

	switch key {
	case "esc", "q", "ctrl+c":
		c.statsPanel = nil
		return
	case "left", "shift+tab":
		d.tab = (d.tab + 3) % 4
	case "right", "tab":
		d.tab = (d.tab + 1) % 4
	case "up", "k":
		p.offset = max(0, p.offset-1)
		return
	case "down", "j":
		p.offset++
		return
	case "enter":
		if d.tab != 3 {
			return
		}

		d.expanded = !d.expanded
	default:
		return
	}

	p.offset = 0

	if d.tab == 3 {
		c.loadTurns()
	}
}

func (c *chat) loadTurns() {
	d := c.statsPanel.contextPanel
	d.turns = []string{"Completed replies · newest first · ↑ fresh/input ↓ output"}

	line := func(prefix string, u agent.Usage) string {
		if !u.Complete {
			return prefix + " · usage unknown"
		}

		return strings.TrimSpace(prefix + " · " + tokenSummary(u) + " " + costLabel(u))
	}
	for r, details := range c.agent.Session().ReplyUsage {
		d.turns = append(d.turns, line(fmt.Sprintf("%d requests · %s", r.Turn.Requests, r.Elapsed), r.Turn))
		if d.expanded {
			if len(details) == 0 {
				d.turns = append(d.turns, line("  Last request", r.Request))
			}

			for i, u := range details {
				d.turns = append(d.turns, line(fmt.Sprintf("  Request %d", i+1), u))
			}
		}
	}
}

func (p statsPanel) contextView(width, height int) string {
	d := p.contextPanel
	w := max(1, width)
	tabs := []string{"Context", "Usage", "Cache", "Turns"}
	tabs[d.tab] = "[" + tabs[d.tab] + "]"

	title := strings.Join(tabs, "   ")
	if len(title) > w {
		title = tabs[d.tab]
	}

	text := d.report
	hint := "← → tabs · ↑↓ scroll · Esc back"

	switch d.tab {
	case 1:
		text = p.card.render(w, "Last turn", p.card.turn)
	case 2:
		text = d.cache
	case 3:
		text = strings.Join(d.turns, "\n")
		hint = "Enter requests · " + hint
	}

	rows := strings.Split(ansi.Hardwrap(text, w, true), "\n")
	n := min(len(rows), max(0, height-2))
	start := min(p.offset, len(rows)-n)

	return terminal.Accent.Render(ansi.Truncate(title, w, "")) + "\n" + strings.Join(rows[start:start+n], "\n") + "\n" + terminal.Dim.Render(ansi.Truncate(hint, w, "…"))
}
