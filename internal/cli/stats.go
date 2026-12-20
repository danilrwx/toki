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

package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
)

var periods = []struct {
	id, label string
	days      int
}{{"today", "Today", 1}, {"week", "7 days", 7}, {"month", "30 days", 30}, {"all", "All time", 0}}

type statsPanel struct {
	card            *statusCard
	loadErr, loaded bool
	log             agent.ActivityLog
	now             time.Time
	period          int
	all             bool
	offset          int
}

func periodIndex(name string) int {
	for i, p := range periods {
		if p.id == name {
			return i
		}
	}

	return -1
}

func (c *chat) openStatus(arg string) tea.Cmd {
	i := periodIndex(arg)
	if i < 0 && arg != "" {
		c.add("Usage: /status [today|week|month|all]")
		return nil
	}

	card := c.statusSnapshot()

	c.statsPanel = &statsPanel{card: card, now: card.at, period: i, all: true}
	if i >= 0 {
		c.loadActivity()
		return nil
	}

	return c.statusLimits()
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

	switch key.String() {
	case "esc", "q", "ctrl+c", "enter":
		c.statsPanel = nil
		return nil
	case "left", "shift+tab":
		p.period = (p.period+len(periods))%(len(periods)+1) - 1
	case "right", "tab":
		p.period = (p.period+2)%(len(periods)+1) - 1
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
		if p.period < 0 {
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
	if p.period < 0 && p.card.source == "" {
		return c.statusLimits()
	}

	if p.period >= 0 && !p.loaded {
		c.loadActivity()
	}

	return nil
}

func (p statsPanel) lines(width int) []string {
	a := p.log.Summary(p.now, periods[p.period].days, p.all)

	scope := "This project"
	if p.all {
		scope = "All projects"
	}

	lines := []string{fmt.Sprintf("%s · %s", scope, periods[p.period].label), strings.Repeat("─", width), fmt.Sprintf("%d sessions · %d projects · %d active days", a.Sessions, a.Projects, len(a.Days))}
	if a.Undated > 0 {
		note := "excluded"
		if periods[p.period].days == 0 {
			note = "included"
		}

		lines = append(lines, fmt.Sprintf("%d older requests without dates · %s", a.Undated, note))
	}

	if a.Skipped > 0 {
		lines = append(lines, fmt.Sprintf("Skipped %d unreadable sessions", a.Skipped))
	}

	if len(a.Days) > 0 {
		span := min(56, width-2)
		if days := periods[p.period].days; days != 0 {
			span = min(days, span)
		}

		counts := make([]int, span)
		peak := 1

		for i := range counts {
			day := p.now.AddDate(0, 0, i+1-span).Format(time.DateOnly)
			counts[i] = a.Days[day].Requests
			peak = max(peak, counts[i])
		}

		var chart strings.Builder
		for _, count := range counts {
			chart.WriteRune([]rune("·▁▂▃▄▅▆▇█")[(8*count+peak-1)/peak])
		}

		lines = append(lines, "", fmt.Sprintf("Requests per day · %s → today", p.now.AddDate(0, 0, 1-span).Format("02 Jan")), chart.String())
	}

	if a.Total.Requests == 0 {
		return append(lines, "", "No requests recorded for this period.")
	}

	lines = append(lines, "", fmt.Sprintf("Requests   %s · %d keepalives", statusNumber(a.Total.Requests), a.Refreshes))
	if a.Total.CacheKnown && a.Total.Input > 0 && a.Total.Complete {
		lines = append(lines, fmt.Sprintf("Cache      %.1f%% of input reused", 100*float64(a.Total.Cached)/float64(a.Total.Input)))
	}

	cols := width - 46

	lines = append(lines, "")
	if cols >= 14 {
		lines = append(lines, fmt.Sprintf("%-*s %15s %16s %12s", cols, "Tokens", "Total", "Without reads", "Output"))
	}

	row := func(label string, u agent.Usage) string {
		if cols < 14 {
			return fmt.Sprintf("%s\n  %s total · %s without reads · %s out", label, usageCell(u, "Total"), usageCell(u, "Without reads"), usageCell(u, "Output"))
		}

		return fmt.Sprintf("%-*s %15s %16s %12s", cols, ansi.Truncate(label, cols, "…"), usageCell(u, "Total"), usageCell(u, "Without reads"), usageCell(u, "Output"))
	}

	lines = append(lines, row("All models", a.Total), fmt.Sprintf("Input      %s uncached · %s cached", usageCell(a.Total, "  Uncached"), usageCell(a.Total, "  Cache read")))
	if a.Total.CacheWrite > 0 {
		lines = append(lines, "Cache writes · "+usageCell(a.Total, "  Cache write"))
	}

	if a.Total.CostKnown {
		lines = append(lines, "Est. API equivalent · "+usageCell(a.Total, "Est. cost"))
	}

	if len(a.Models) > 0 {
		lines = append(lines, "", "By model · dated requests")
		names := slices.Sorted(maps.Keys(a.Models))
		slices.SortStableFunc(names, func(x, y string) int { return cmp.Compare(a.Models[y].Requests, a.Models[x].Requests) })

		for _, name := range names {
			lines = append(lines, row(strings.Join(strings.Fields(strings.Map(clean, name)), " "), a.Models[name]))
		}
	}

	return lines
}

func (p statsPanel) tabs(width int) string {
	tabs := []string{"Session", "Today", "7 days", "30 days", "All time"}
	if width < 49 {
		tabs = []string{"Chat", "1d", "7d", "30d", "All"}
	}

	if width < 29 {
		return accent.Render("‹ " + tabs[p.period+1] + " ›")
	}

	for i, label := range tabs {
		if i == p.period+1 {
			tabs[i] = marker.Render("[ " + label + " ]")
		} else {
			tabs[i] = dim.Render(label)
		}
	}

	return strings.Join(tabs, "  ")
}

func (p statsPanel) view(width, height int) string {
	w := min(76, width-2)
	margin := strings.Repeat(" ", (width-w)/2)
	hint := "← → tabs · ↑↓ scroll · Esc back"

	var rows []string

	switch {
	case p.period < 0:
		rows = strings.Split(p.card.render(w), "\n")
	case p.loadErr:
		rows = []string{"Cannot read session counters"}
	default:
		hint = "← → tabs · P project · ↑↓ scroll · Esc back"

		inner := w
		if w >= 48 {
			inner -= 4
		}

		for i, line := range p.lines(inner) {
			if i == 0 && w >= 48 {
				rows = append(rows, dim.Render("╭─ ")+accent.Render(line)+dim.Render(" "+strings.Repeat("─", inner-ansi.StringWidth(line)-1)+"╮"))
				continue
			}

			if i == 1 && w >= 48 {
				continue
			}

			if i == 0 || strings.HasPrefix(line, "All models") {
				line = accent.Render(line)
			} else if i == 1 || strings.ContainsAny(line, "▁▂▃▄▅▆▇█") {
				line = marker.Render(line)
			}

			for _, part := range strings.Split(ansi.Hardwrap(line, inner, true), "\n") {
				if w >= 48 {
					part = dim.Render("│ ") + part + strings.Repeat(" ", max(0, inner-ansi.StringWidth(part))) + dim.Render(" │")
				}

				rows = append(rows, part)
			}
		}

		if w >= 48 {
			rows = append(rows, dim.Render("╰"+strings.Repeat("─", w-2)+"╯"))
		}
	}

	n := min(height-3, len(rows))

	offset := min(p.offset, len(rows)-n)
	if offset+n < len(rows) {
		hint = "↓ more · " + hint
	}

	tabs := p.tabs(w)

	screen := []string{margin + strings.Repeat(" ", max(0, (w-ansi.StringWidth(tabs))/2)) + tabs, ""}
	for _, row := range rows[offset : offset+n] {
		screen = append(screen, margin+row)
	}

	for len(screen) < height-1 {
		screen = append(screen, "")
	}

	return strings.Join(append(screen, margin+dim.Render(ansi.Truncate(hint, w, "…"))), "\n")
}

func (paths appPaths) periodUsage(out io.Writer, period string, all, asJSON bool) error {
	if period == "" {
		period = "all"
	}

	i := periodIndex(period)
	if i < 0 {
		return fmt.Errorf("unknown period: use today, week, month or all")
	}

	base, err := agent.OpenSessionAt(paths.home, paths.project, false)
	if err != nil {
		return err
	}

	log, err := base.ActivityLog(all)
	if err != nil {
		return err
	}

	panel := statsPanel{log: log, now: time.Now(), period: i, all: all}
	if asJSON {
		return json.NewEncoder(out).Encode(log.Summary(panel.now, periods[i].days, all))
	}

	_, err = fmt.Fprintln(out, strings.Join(panel.lines(76), "\n"))

	return err
}
