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
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
)

// Snapshot the numbers once, but lay out the card again on terminal resize.
type statusCard struct {
	model, project, effort, version string
	used, window                    int
	approximate                     bool
	turn, total                     agent.Usage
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
		name = "Select a model · Ctrl+P"
	}

	used, estimated := c.agent.ContextSize()
	limit, _ := c.contextWindow()
	stats := c.agent.Stats()
	project := filepath.Base(c.cfg.paths.project)

	return &statusCard{model: name, project: project, effort: c.currentEffort(), version: c.cfg.version, used: used, window: limit, approximate: estimated || m.ContextWindow == 0, turn: stats.Turn, total: stats.Total, at: time.Now()}
}

func statusNumber(n int) string {
	text := strconv.Itoa(n)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}

	return text
}

func meter(pct float64, width int) string {
	fill := min(width, max(0, int(math.Round(float64(width)*pct/100))))
	return marker.Render(strings.Repeat("━", fill)) + dim.Render(strings.Repeat("─", width-fill))
}

func (s *statusCard) render(w int, column string, comparison agent.Usage) string {
	framed := w >= 48
	if framed {
		w -= 4
	}

	var lines []string

	line := func(value string) {
		value = ansi.Truncate(value, w, "…")
		if framed {
			value = dim.Render("│ ") + value + strings.Repeat(" ", max(0, w-ansi.StringWidth(value))) + dim.Render(" │")
		}

		lines = append(lines, value)
	}
	field := func(label, value string) {
		value = strings.Join(strings.Fields(strings.Map(clean, value)), " ")
		line(dim.Render(fmt.Sprintf("%-10s", label)) + value)
	}

	title := "Toki"
	if s.version != "" {
		title += " " + ansi.Truncate(strings.Join(strings.Fields(strings.Map(clean, s.version)), " "), 22, "…")
	}

	if framed {
		lines = append(lines, dim.Render("╭─ ")+accent.Render(title)+dim.Render(" "+strings.Repeat("─", w-ansi.StringWidth(title)-1)+"╮"))
	} else {
		line(accent.Render(title))
	}

	model := strings.Join(strings.Fields(strings.Map(clean, s.model)), " ")
	if ansi.StringWidth(model+" · "+s.effort)+10 <= w {
		field("Model", model+" · "+s.effort)
	} else {
		line(dim.Render("Model · " + s.effort))

		for _, part := range strings.Split(ansi.Hardwrap(model, w, true), "\n") {
			line(part)
		}
	}

	if s.project != "." && s.project != "" {
		field("Project", s.project)
	}

	context := "—"
	if s.used > 0 {
		context = tokenCount(s.used) + " tokens"
	}

	if s.window > 0 {
		pct := 100 * float64(s.used) / float64(s.window)

		context = fmt.Sprintf("%.1f%% used · %s / %s", pct, tokenCount(s.used), tokenCount(s.window))
		if s.approximate {
			context = "~" + context
		}
	}

	gauge := func(name, value string, pct float64) {
		label := dim.Render(fmt.Sprintf("%-10s", name))
		if size := min(18, w-12-ansi.StringWidth(value)); size >= 6 {
			label += meter(pct, size) + "  "
		}

		line(label + value)
	}
	if s.window > 0 {
		gauge("Context", context, 100*float64(s.used)/float64(s.window))
	} else {
		field("Context", context)
	}

	if s.total.CacheKnown && s.total.Input > 0 && s.total.Complete {
		pct := 100 * float64(s.total.Cached) / float64(s.total.Input)
		gauge("Cache", fmt.Sprintf("%.1f%% hit · session", pct), pct)
	}

	if s.source != "" {
		line("")

		subtitle := s.source
		if windows := quotaWindows(s.limits, s.at); len(windows) > 0 {
			subtitle += " · as of " + windows[0].quota.Seen.Local().Format("15:04")
		}

		line(accent.Render("Subscription") + dim.Render(" · "+subtitle))

		if s.notice != "" {
			line(dim.Render(strings.Join(strings.Fields(strings.Map(clean, s.notice)), " ")))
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

			gauge(item.name, value, q.Remaining)
		}
	}

	if s.total.Requests == 0 && comparison.Requests == 0 {
		line("")
		line(dim.Render("No requests yet"))
	} else {
		line("")

		row := func(label, left, right string) {
			if w < 38 || len(left)+len(right)+18 > w {
				line(label)

				if len(left)+len(right)+5 > w {
					line("  " + left)
					line("  " + right)
				} else {
					line("  " + left + " / " + right)
				}

				return
			}

			col := (w - 16) / 2

			formatted := fmt.Sprintf("%-*s%*s%*s", w-2*col, label, col, left, col, right)
			switch label {
			case "Tokens":
				line(accent.Render(formatted))
			case "Without reads":
				line(marker.Render(formatted))
			case "  Cache read", "  Uncached", "  Cache write":
				line(dim.Render(formatted))
			default:
				line(formatted)
			}
		}

		if w < 38 {
			line(accent.Render("Session / " + column))
		} else {
			row("Tokens", "Session", column)
			line(dim.Render(strings.Repeat("─", w)))
		}

		for _, key := range []string{"Requests", "Input", "  Uncached", "  Cache read", "  Cache write", "Output", "Total", "Without reads", "Est. cost"} {
			a, b := usageCell(s.total, key), usageCell(comparison, key)
			if key == "  Cache write" && comparison.CacheWrite == 0 && s.total.CacheWrite == 0 || key == "Est. cost" && a == "—" && b == "—" {
				continue
			}

			row(key, a, b)
		}

		if s.total.Standard.Requests+s.total.Extended.Requests+comparison.Standard.Requests+comparison.Extended.Requests > 0 {
			line("")
			line(accent.Render("Input tiers · measured requests"))

			for _, tier := range []struct {
				name        string
				left, right agent.TierUsage
			}{{"Standard", s.total.Standard, comparison.Standard}, {"Extended", s.total.Extended, comparison.Extended}} {
				row(tier.name, tierCell(tier.left), tierCell(tier.right))

				if tier.left.Requests+tier.right.Requests > 0 {
					row("  Input", tierCount(tier.left), tierCount(tier.right))
				}
			}
		}

		if s.total.ReferenceCost || comparison.ReferenceCost {
			line(dim.Render("API equivalent · not subscription charges"))
		}
	}

	if framed {
		lines = append(lines, dim.Render("╰"+strings.Repeat("─", w+2)+"╯"))
	}

	return strings.Join(lines, "\n")
}

func usageCell(u agent.Usage, key string) string {
	if u.Requests == 0 {
		return "—"
	}

	if key == "Requests" {
		return statusNumber(u.Requests)
	}

	if !u.Complete {
		return "—"
	}

	switch key {
	case "Input":
		return tokenCount(u.Input)
	case "Output":
		return tokenCount(u.Output)
	case "Total":
		return tokenCount(u.Input + u.Output)
	case "Est. cost":
		if u.CostKnown {
			return fmt.Sprintf("~$%.6f", u.Cost)
		}
	}

	if !u.CacheKnown {
		return "—"
	}

	switch key {
	case "  Uncached":
		return tokenCount(u.Input - u.Cached - u.CacheWrite)
	case "  Cache read":
		return tokenCount(u.Cached)
	case "  Cache write":
		return tokenCount(u.CacheWrite)
	case "Without reads":
		return tokenCount(u.Input - u.Cached + u.Output)
	}

	return "—"
}

func tierCount(t agent.TierUsage) string {
	if t.Requests == 0 {
		return "—"
	}

	return tokenCount(t.Input)
}

func tierCell(t agent.TierUsage) string {
	if t.Requests == 0 {
		return "—"
	}

	n := statusNumber(t.Requests) + " req"
	if t.CostKnown {
		n += fmt.Sprintf(" · ~$%.4f", t.Cost)
	}

	return n
}
