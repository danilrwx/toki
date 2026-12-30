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
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

// Snapshot the numbers once, but lay out the card again on terminal resize.
type statusCard struct {
	model, project, effort, version string
	used, window                    int
	approximate                     bool
	turn, total, children           agent.Usage
	childCount                      int
	source, notice                  string
	limits                          agent.Limits
	at                              time.Time
}

func (c *chat) statusSnapshot() *statusCard {
	s := c.agent.Session()
	m := c.cfg.Models[s.Alias]

	name := s.ModelID
	if name == "" {
		name = m.ID
	}

	if m.Provider != "" {
		name = m.Provider + "/" + name
	}

	if name == "" {
		name = "Select a model · " + c.modelShortcut()
	}

	used, estimated := c.agent.ContextSize()
	limit, _ := c.contextWindow()
	stats := c.agent.Stats()
	project := filepath.Base(c.cfg.Paths.Project)

	var children []agent.ChildInfo
	if pool := c.agent.Children(); pool != nil {
		children = pool.List()
	}

	var usage []agent.Usage
	for _, j := range children {
		usage = append(usage, j.Usage)
	}

	return &statusCard{childCount: len(children), children: agent.SumUsage(usage), model: name, project: project, effort: c.currentEffort(), version: c.cfg.Version, used: used, window: limit, approximate: estimated || m.ContextWindow == 0, turn: stats.Turn, total: stats.Total, at: time.Now()}
}

func meter(pct float64, width int, color lipgloss.ANSIColor) string {
	fill := min(width, max(0, int(math.Round(float64(width)*pct/100))))
	return ink(color, strings.Repeat("━", fill)) + terminal.Dim.Render(strings.Repeat("─", width-fill))
}

func (s *statusCard) render(w int, column string, comparison agent.Usage) string {
	return s.renderPanel(w, column, comparison, nil)
}

func (s *statusCard) renderPanel(w int, column string, comparison agent.Usage, savings *agent.ContextStats) string {
	framed := w >= 48
	if framed {
		w -= 4
	}

	var lines []string

	line := func(value string) {
		value = ansi.Truncate(value, w, "…")
		if framed {
			value = panelRow(value, w+4)
		}

		lines = append(lines, value)
	}

	title := "Toki"
	if s.version != "" {
		title += " " + ansi.Truncate(strings.Join(strings.Fields(strings.Map(terminal.Clean, s.version)), " "), 22, "…")
	}

	if framed {
		lines = append(lines, panelTop(title, w+4))
	} else {
		line(terminal.Accent.Render(title))
	}

	if savings != nil {
		renderSavings(w, *savings, s.total, line)
	} else {
		s.renderUsage(w, column, comparison, line)
	}

	if framed {
		lines = append(lines, panelBottom(w+4))
	}

	return strings.Join(lines, "\n")
}

func (s *statusCard) renderUsage(w int, column string, comparison agent.Usage, line func(string)) {
	field := func(label, value string) {
		value = strings.Join(strings.Fields(strings.Map(terminal.Clean, value)), " ")
		line(terminal.Dim.Render(fmt.Sprintf("%-10s", label)) + value)
	}

	model := strings.Join(strings.Fields(strings.Map(terminal.Clean, s.model)), " ")
	if ansi.StringWidth(model+" · "+s.effort)+10 <= w {
		field("Model", model+" · "+s.effort)
	} else {
		line(terminal.Dim.Render("Model · " + s.effort))

		for _, part := range strings.Split(ansi.Hardwrap(model, w, true), "\n") {
			line(part)
		}
	}

	if s.project != "." && s.project != "" {
		field("Project", s.project)
	}

	context := "—"
	if s.used > 0 {
		context = terminal.TokenCount(s.used) + " tokens"
	}

	if s.window > 0 {
		pct := 100 * float64(s.used) / float64(s.window)

		context = fmt.Sprintf("%.1f%% used · %s / %s", pct, terminal.TokenCount(s.used), terminal.TokenCount(s.window))
		if s.approximate {
			context = "~" + context
		}
	}

	gauge := func(name, value string, pct float64, color lipgloss.ANSIColor) {
		label := terminal.Dim.Render(fmt.Sprintf("%-10s", name))
		if size := min(30, w-12-ansi.StringWidth(value)); size >= 6 {
			label += meter(pct, size, color) + "  "
		}

		line(label + ink(color, value))
	}
	if s.window > 0 {
		pct := 100 * float64(s.used) / float64(s.window)
		gauge("Context", context, pct, pressureColor(pct))
	} else {
		field("Context", context)
	}

	if s.total.CacheKnown && s.total.Input > 0 && s.total.Complete {
		pct := 100 * float64(s.total.Cached) / float64(s.total.Input)
		gauge("Cache", fmt.Sprintf("%.1f%% hit · session", pct), pct, green)
	}

	if s.childCount > 0 {
		field("Agents", fmt.Sprintf("%d · %s", s.childCount, childUsage(s.children)))
		field("Combined", childUsage(agent.SumUsage([]agent.Usage{s.total, s.children})))
	}

	if s.source != "" {
		line("")

		subtitle := s.source
		if windows := quotaWindows(s.limits, s.at); len(windows) > 0 {
			subtitle += " · as of " + windows[0].quota.Seen.Local().Format("15:04")
		}

		line(terminal.Accent.Render("Subscription") + terminal.Dim.Render(" · "+subtitle))

		if s.notice != "" {
			line(terminal.Dim.Render(strings.Join(strings.Fields(strings.Map(terminal.Clean, s.notice)), " ")))
		}

		for _, item := range quotaWindows(s.limits, s.at) {
			q := item.quota

			value := remainingPercent(q) + " left"
			if !q.Reset.IsZero() {
				value += " · resets " + q.Reset.Local().Format("02 Jan 15:04 MST")
			}

			if w < 46 {
				value = remainingPercent(q) + " left"
				if !q.Reset.IsZero() {
					value += " · " + q.Reset.Local().Format("02 Jan 15:04")
				}
			}

			gauge(item.name, value, q.Remaining, pressureColor(100-q.Remaining))
		}
	}

	if s.total.Requests == 0 && comparison.Requests == 0 {
		line("")
		line(terminal.Dim.Render("No requests yet"))
	} else {
		line("")

		row := func(label, left, right string) {
			if w < 38 || len(left)+len(right)+18 > w {
				line(terminal.Dim.Render(label))
				left, right = usageValue(label, left), usageValue(label, right)

				if ansi.StringWidth(left)+ansi.StringWidth(right)+5 > w {
					line("  " + left)
					line("  " + right)
				} else {
					line("  " + left + " / " + right)
				}

				return
			}

			col := min(24, (w-16)/2)

			values := fmt.Sprintf("%*s%*s", col, left, col, right)
			if label == "Tokens" {
				line(terminal.Accent.Render(fmt.Sprintf("%-16s", label) + values))
				return
			}

			line(terminal.Dim.Render(fmt.Sprintf("%-16s", label)) + usageValue(label, values))
		}

		if w < 38 {
			line(terminal.Accent.Render("Session / " + column))
		} else {
			row("Tokens", "Session", column)
			line(terminal.Dim.Render(strings.Repeat("─", w)))
		}

		for _, key := range []string{"Requests", "Input", "  Uncached", "  Cache read", "  Cache write", "Output", "Total", "Without reads", "Est. cost"} {
			a, b := terminal.UsageCell(s.total, key), terminal.UsageCell(comparison, key)
			if key == "  Cache write" && comparison.CacheWrite == 0 && s.total.CacheWrite == 0 || key == "Est. cost" && a == "—" && b == "—" {
				continue
			}

			row(key, a, b)
		}

		if s.total.Standard.Requests+s.total.Extended.Requests+comparison.Standard.Requests+comparison.Extended.Requests > 0 {
			line("")
			line(terminal.Accent.Render("Input tiers · measured requests"))

			for _, tier := range []struct {
				name        string
				left, right agent.TierUsage
			}{{"Standard", s.total.Standard, comparison.Standard}, {"Extended", s.total.Extended, comparison.Extended}} {
				row(tier.name, terminal.TierCell(tier.left), terminal.TierCell(tier.right))

				if tier.left.Requests+tier.right.Requests > 0 {
					row("  Input", terminal.TierCount(tier.left), terminal.TierCount(tier.right))
				}
			}
		}

		if s.total.ReferenceCost || comparison.ReferenceCost {
			line(terminal.Dim.Render("API equivalent · not subscription charges"))
		}
	}
}

func renderSavings(w int, stats agent.ContextStats, total agent.Usage, line func(string)) {
	row := func(label, value string) {
		pad := max(1, w-ansi.StringWidth(label)-ansi.StringWidth(value))
		line(terminal.Dim.Render(label) + strings.Repeat(" ", pad) + value)
	}
	percent := func(label string, n, d int) {
		if d <= 0 {
			row(label, "—")
			return
		}

		pct := 100 * float64(n) / float64(d)

		value := ink(green, fmt.Sprintf("%.1f%%", pct))
		if space := w - len(label) - ansi.StringWidth(value) - 4; space >= 8 && pct >= 0 {
			value = meter(pct, min(32, space), green) + "  " + value
		}

		row(label, value)
	}

	line(terminal.Accent.Render("Tool output · current context"))
	row("Measured results", fmt.Sprintf("%d / %d", stats.MeasuredResults, stats.Results))

	if stats.MeasuredResults > 0 {
		row("Original", contextBytes(stats.OriginalBytes))
		row("In context", contextBytes(stats.ProjectedBytes))
		percent("Reduced", stats.OriginalBytes-stats.ProjectedBytes, stats.OriginalBytes)
	} else if stats.Results > 0 {
		line(terminal.Dim.Render("No original sizes recorded"))
	} else {
		line(terminal.Dim.Render("No tool results yet"))
	}

	line("")
	line(terminal.Accent.Render("Optimizations"))

	filtered := "—"
	if stats.MeasuredResults > 0 {
		filtered = terminal.StatusNumber(stats.FilteredResults)
	}

	row("Filtered results", filtered)
	row("Exact repeats", terminal.StatusNumber(stats.Repeats))
	row("File diffs", terminal.StatusNumber(stats.FileDiffs))
	row("Archived results", terminal.StatusNumber(stats.ArchivedTools))
	row("Archived images", terminal.StatusNumber(stats.ArchivedImages))
	row("Recorded compactions", terminal.StatusNumber(stats.Compactions))

	// A hint shown once tells a reader more than a zero that can never be wrong.
	if stats.RepeatMisses > 0 {
		row("Ignored hints", terminal.StatusNumber(stats.RepeatMisses))
	}

	if stats.Corrections > 0 {
		row("Accepted corrections", fmt.Sprintf("%s / %s", terminal.StatusNumber(stats.CorrectionHits), terminal.StatusNumber(stats.Corrections)))
	}

	line("")
	line(terminal.Accent.Render("Prompt cache · session"))
	row("Total input", terminal.UsageCell(total, "Input"))
	row("Cache read", ink(green, terminal.UsageCell(total, "  Cache read")))

	if total.CacheWrite > 0 {
		row("Cache write", terminal.UsageCell(total, "  Cache write"))
	}

	row("Uncached", terminal.UsageCell(total, "  Uncached"))

	if total.Requests > 0 && total.Complete && total.CacheKnown {
		percent("Cache hit", total.Cached, total.Input)
	} else {
		row("Cache hit", "—")
	}
}
