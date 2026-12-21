// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"strings"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

type contextPanel struct {
	tab      int
	report   contextOverview
	cache    string
	turns    []string
	expanded bool
}

func (c *chat) openContext(arg string) {
	d := &contextPanel{tab: map[string]int{"usage": 1, "cache": 2, "turns": 3}[arg], report: c.contextOverview(), cache: c.cacheReport()}

	c.statsPanel = &statsPanel{period: -1, card: c.statusSnapshot(), contextPanel: d}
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
	d.turns = []string{terminal.Accent.Render("Completed replies") + terminal.Dim.Render(" · newest first · ↑ fresh/input ↓ output")}

	line := func(prefix string, u agent.Usage) string {
		if !u.Complete {
			return prefix + " · usage unknown"
		}

		return strings.TrimSpace(prefix + " · " + coloredTokens(u) + " " + ink(gold, costLabel(u)))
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
