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
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

type statsPanel struct {
	tools           *toolPanel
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
	if p.period == len(terminal.Periods) && p.savings == nil && c.cancel == nil {
		stats := c.agent.ContextStats()
		p.savings = &stats
	}

	if p.tools != nil {
		return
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

	if p.tools != nil {
		return c.toolKey(key.String())
	}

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
	if d := p.contextPanel; d != nil {
		return panelTabs(width, []string{"Context", "Usage", "Cache", "Turns"}, d.tab)
	}

	tabs := []string{"Session", "Today", "7 days", "30 days", "All time", "Savings"}
	if width < 69 {
		tabs = []string{"Chat", "1d", "7d", "30d", "All", "Savings"}
	}

	return panelTabs(width, tabs, p.period+1)
}

func panelTabs(width int, tabs []string, selected int) string {
	if width < 51 {
		return terminal.Accent.Render("‹ " + tabs[selected] + " ›")
	}

	for i, label := range tabs {
		if i == selected {
			tabs[i] = terminal.Marker.Render("[ " + label + " ]")
		} else {
			tabs[i] = terminal.Dim.Render("  " + label + "  ")
		}
	}

	return strings.Join(tabs, " ")
}

func (p statsPanel) view(width, height int) string {
	if p.tools != nil {
		return p.tools.view(width, height, p.offset)
	}

	if p.recap != "" {
		return p.recapView(width, height)
	}

	w := max(1, width)
	margin := ""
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

	if p.period == len(terminal.Periods) && p.savings == nil {
		rows = []string{"Savings are available after the current operation finishes."}

		if framed {
			inner := w - 4

			rows = nil
			for _, line := range strings.Split(ansi.Hardwrap("Savings are available after the current operation finishes.", inner, true), "\n") {
				rows = append(rows, terminal.Dim.Render("│ ")+line+strings.Repeat(" ", max(0, inner-ansi.StringWidth(line)))+terminal.Dim.Render(" │"))
			}
		}
	}

	if d := p.contextPanel; p.activityTab() || d != nil && d.tab != 1 {
		inner := w
		if framed {
			inner -= 4
		}

		var lines []string
		if d == nil {
			lines = p.activityRows(inner, activity)
		} else {
			switch d.tab {
			case 0:
				lines = d.report.rows(inner)
			case 2:
				lines = strings.Split(d.cache, "\n")
			case 3:
				lines = d.turns
				hint = "Enter requests · " + hint
			}
		}

		rows = nil

		for _, line := range lines {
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

// activityRows keeps period data separate from the current session. On wide
// terminals, the model breakdown stays next to the summary, not at the edge.
func (p statsPanel) activityRows(width int, activity agent.Activity) []string {
	if p.loadErr {
		return []string{"Cannot read session counters"}
	}

	period := terminal.Periods[p.period]

	scope := "This project"
	if p.all {
		scope = "All projects"
	}

	left := []string{
		terminal.Accent.Render(period.Label + " · " + scope),
		fmt.Sprintf("%d sessions · %d projects · %d active days", activity.Sessions, activity.Projects, len(activity.Days)),
	}

	if activity.Skipped > 0 {
		left = append(left, fmt.Sprintf("Skipped %d unreadable sessions", activity.Skipped))
	}

	left = append(left, "", terminal.Accent.Render("Token usage · "+period.Label))

	for _, key := range []string{"Requests", "Input", "  Uncached", "  Cache read", "  Cache write", "Output", "Total", "Without reads", "Est. cost"} {
		value := terminal.UsageCell(activity.Total, key)
		if key == "  Cache write" && activity.Total.CacheWrite == 0 || key == "Est. cost" && value == "—" {
			continue
		}

		label := key
		if key == "  Uncached" {
			label = "  Fresh input"
		}

		left = append(left, fmt.Sprintf("%-16s %s", label, value))
	}

	if activity.Total.Standard.Requests+activity.Total.Extended.Requests > 0 {
		left = append(left, "", terminal.Accent.Render("Input tiers · "+period.Label+" · measured requests"))
		for _, tier := range []struct {
			name  string
			usage agent.TierUsage
		}{{"Standard", activity.Total.Standard}, {"Extended", activity.Total.Extended}} {
			left = append(left, fmt.Sprintf("%-16s %s", tier.name, terminal.TierCell(tier.usage)))
			if tier.usage.Requests > 0 {
				left = append(left, fmt.Sprintf("%-16s %s", "  Input", terminal.TierCount(tier.usage)))
			}
		}
	}

	if activity.Total.ReferenceCost {
		left = append(left, "API equivalent · not subscription charges")
	}

	if period.Days != 1 && len(activity.Days) > 0 {
		lines := period.ActivityLines(min(width, 56), activity, p.now, p.all, false)
		for i, line := range lines {
			if strings.HasPrefix(line, "Requests per day") && i+1 < len(lines) {
				left = append(left, "", terminal.Accent.Render("Activity"), line, terminal.Marker.Render(lines[i+1]))
				break
			}
		}
	}

	models := append([]string{terminal.Accent.Render("Models · " + period.Label + " · estimated API cost")}, terminal.ModelTable(activity, min(width, 80))...)
	if width < 100 {
		return append(append(left, ""), models...)
	}

	leftWidth := min(56, (width-4)/2)
	rightWidth := min(80, width-leftWidth-4)
	models = append([]string{terminal.Accent.Render("Models · " + period.Label + " · estimated API cost")}, terminal.ModelTable(activity, rightWidth)...)
	// Wrap before joining so neither column can overwrite its neighbour.
	var wrapped []string
	for _, line := range left {
		wrapped = append(wrapped, strings.Split(ansi.Hardwrap(line, leftWidth, true), "\n")...)
	}

	left = wrapped

	wrapped = nil
	for _, line := range models {
		wrapped = append(wrapped, strings.Split(ansi.Hardwrap(line, rightWidth, true), "\n")...)
	}

	models = wrapped

	rows := make([]string, max(len(left), len(models)))
	for i := range rows {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}

		if i < len(models) {
			r = models[i]
		}

		rows[i] = l + strings.Repeat(" ", max(0, leftWidth-ansi.StringWidth(l))) + "    " + r
	}

	return rows
}
