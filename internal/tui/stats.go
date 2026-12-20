// Copyright 2026 Daniil Antoshin
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

type statsPanel struct {
	stopRecap       context.CancelFunc
	recap           string
	contextPanel    *contextPanel
	card            *statusCard
	savings         *agent.ContextStats
	loadErr, loaded bool
	log             agent.ActivityLog
	now             time.Time
	period          int
	all             bool
	offset          int
}

func (c *chat) openStatus(arg string) tea.Cmd {
	i := terminal.PeriodIndex(arg)
	if arg == "savings" {
		i = len(terminal.Periods)
	} else if i < 0 && arg != "" {
		c.add("Usage: /status [today|week|month|all|savings]")
		return nil
	}

	card := c.statusSnapshot()

	c.statsPanel = &statsPanel{card: card, now: card.at, period: i, all: true}
	c.loadStatusTab()

	return c.statusLimits()
}

// Session precedes the activity periods; Savings follows them.
func (p statsPanel) activityTab() bool { return p.period >= 0 && p.period < len(terminal.Periods) }

func (c *chat) loadStatusTab() {
	p := c.statsPanel
	if p.period == len(terminal.Periods) && p.savings == nil {
		stats := c.agent.ContextStats()
		p.savings = &stats
	}

	if p.activityTab() && !p.loaded {
		c.loadActivity()
	}
}

func (c *chat) loadActivity() {
	p := c.statsPanel
	log, err := c.agent.Session().ActivityLog(true)
	p.log = log
	p.loadErr = err != nil
	p.loaded = true
}

func (c *chat) statusLimits() tea.Cmd {
	card := c.statsPanel.card
	if !c.cfg.Models[c.agent.Session().Alias].ChatGPT {
		return nil
	}

	card.limits = c.agent.Limits()

	card.source = "ChatGPT"
	if len(quotaWindows(card.limits, card.at)) == 0 {
		return c.startLimits(card.at, card)
	}

	return nil
}

func (c *chat) statsKey(key tea.KeyMsg) tea.Cmd {
	p := c.statsPanel

	if p.recap != "" {
		switch key.String() {
		case "ctrl+r", "esc", "q", "ctrl+c", "enter":
			p.stopRecap()

			c.statsPanel = nil
		case "up", "k":
			p.offset = max(0, p.offset-1)
		case "down", "j":
			p.offset++
		}

		return nil
	}

	if p.contextPanel != nil {
		c.contextKey(key.String())
		return nil
	}

	switch key.String() {
	case "esc", "q", "ctrl+c", "enter":
		c.statsPanel = nil
		return nil
	case "left", "shift+tab":
		p.period--
		if p.period < -1 {
			p.period = len(terminal.Periods)
		}
	case "right", "tab":
		p.period++
		if p.period > len(terminal.Periods) {
			p.period = -1
		}
	case "s":
		p.period = -1
	case "d":
		p.period = 0
	case "w":
		p.period = 1
	case "m":
		p.period = 2
	case "a":
		p.period = 3
	case "p":
		if !p.activityTab() {
			return nil
		}

		p.all = !p.all
	case "up", "k":
		p.offset = max(0, p.offset-1)
		return nil
	case "down", "j":
		p.offset++
		return nil
	default:
		return nil
	}

	p.offset = 0

	c.loadStatusTab()

	return nil
}

func (p statsPanel) tabs(width int) string {
	tabs := []string{"Session", "Today", "7 days", "30 days", "All time", "Savings"}
	if width < 69 {
		tabs = []string{"Chat", "1d", "7d", "30d", "All", "Savings"}
	}

	if width < 51 {
		return terminal.Accent.Render("‹ " + tabs[p.period+1] + " ›")
	}

	for i, label := range tabs {
		if i == p.period+1 {
			tabs[i] = terminal.Marker.Render("[ " + label + " ]")
		} else {
			tabs[i] = terminal.Dim.Render("  " + label + "  ")
		}
	}

	return strings.Join(tabs, " ")
}

func (p statsPanel) view(width, height int) string {
	if p.recap != "" {
		return p.recapView(width, height)
	}

	if p.contextPanel != nil {
		return p.contextView(width, height)
	}

	w := min(104, width-2)
	margin := strings.Repeat(" ", (width-w)/2)
	hint := "← → tabs · ↑↓ scroll · Esc back"
	column, comparison := "Last turn", p.card.turn

	var activity agent.Activity

	if p.activityTab() {
		hint = "← → tabs · P project · ↑↓ scroll · Esc back"
		activity = p.log.Summary(p.now, terminal.Periods[p.period].Days, p.all)

		column = terminal.Periods[p.period].Label
		if p.all {
			column += " · All projects"
		} else {
			column += " · This project"
		}

		if w < 68 {
			column = terminal.Periods[p.period].Label
		}

		comparison = activity.Total
	}

	var savings *agent.ContextStats
	if p.period == len(terminal.Periods) {
		savings = p.savings
	}

	rows := strings.Split(p.card.renderPanel(w, column, comparison, savings), "\n")
	framed := w >= 48 && height >= 7
	available := height - 2

	var title, bottom string
	if framed {
		title, bottom, rows = rows[0], rows[len(rows)-1], rows[1:len(rows)-1]
		available -= 2
	}

	if p.activityTab() {
		inner := w
		if framed {
			inner -= 4
		}

		lines := terminal.Periods[p.period].ActivityLines(inner, activity, p.now, p.all, p.card == nil)
		if p.loadErr {
			lines = []string{"Cannot read session counters"}
		}

		for i, line := range lines {
			if i == 0 || strings.HasPrefix(line, "All models") {
				line = terminal.Accent.Render(line)
			} else if strings.HasPrefix(line, "Model ") || strings.HasPrefix(line, "─") {
				line = terminal.Dim.Render(line)
			} else if strings.ContainsAny(line, "▁▂▃▄▅▆▇█") {
				line = terminal.Marker.Render(line)
			}

			for _, part := range strings.Split(ansi.Hardwrap(line, inner, true), "\n") {
				if framed {
					part = terminal.Dim.Render("│ ") + part + strings.Repeat(" ", max(0, inner-ansi.StringWidth(part))) + terminal.Dim.Render(" │")
				}

				rows = append(rows, part)
			}
		}
	}

	n := min(available, len(rows))

	offset := min(p.offset, len(rows)-n)
	if offset+n < len(rows) {
		hint = "↓ more · " + hint
	}

	tabs := p.tabs(w)

	screen := []string{margin + strings.Repeat(" ", max(0, (w-ansi.StringWidth(tabs))/2)) + tabs}
	if framed {
		screen = append(screen, margin+title)
	}

	for _, row := range rows[offset : offset+n] {
		screen = append(screen, margin+row)
	}

	if framed {
		for i := n; i < available; i++ {
			screen = append(screen, margin+terminal.Dim.Render("│"+strings.Repeat(" ", w-2)+"│"))
		}

		screen = append(screen, margin+bottom)
	}

	for len(screen) < height-1 {
		screen = append(screen, "")
	}

	return strings.Join(append(screen, margin+terminal.Dim.Render(ansi.Truncate(hint, w, "…"))), "\n")
}
