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

package terminal

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
)

type Period struct {
	ID, Label string
	Days      int
}

var Periods = [...]Period{{"today", "Today", 1}, {"week", "7 days", 7}, {"month", "30 days", 30}, {"all", "All time", 0}}

func PeriodIndex(name string) int {
	for i, p := range Periods {
		if p.ID == name {
			return i
		}
	}

	return -1
}

// ActivityLines prints totals only if the caller has no separate summary card.
func (p Period) ActivityLines(width int, a agent.Activity, now time.Time, all, totals bool) []string {
	scope := "This project"
	if all {
		scope = "All projects"
	}

	lines := []string{fmt.Sprintf("%s · %s", scope, p.Label), strings.Repeat("─", width), fmt.Sprintf("%d sessions · %d projects · %d active days", a.Sessions, a.Projects, len(a.Days))}
	if a.Undated > 0 {
		note := "excluded"
		if p.Days == 0 {
			note = "included"
		}

		lines = append(lines, fmt.Sprintf("%d older requests without dates · %s", a.Undated, note))
	}

	if a.Skipped > 0 {
		lines = append(lines, fmt.Sprintf("Skipped %d unreadable sessions", a.Skipped))
	}

	if len(a.Days) > 0 {
		span := min(56, width-2)
		if days := p.Days; days != 0 {
			span = min(days, span)
		}

		counts := make([]int, span)
		peak := 1

		for i := range counts {
			day := now.AddDate(0, 0, i+1-span).Format(time.DateOnly)
			counts[i] = a.Days[day].Requests
			peak = max(peak, counts[i])
		}

		var chart strings.Builder
		for _, count := range counts {
			chart.WriteRune([]rune("·▁▂▃▄▅▆▇█")[(8*count+peak-1)/peak])
		}

		lines = append(lines, "", fmt.Sprintf("Requests per day · %s → today", now.AddDate(0, 0, 1-span).Format("02 Jan")), chart.String())
	}

	if a.Total.Requests == 0 {
		return append(lines, "", "No requests recorded for this period.")
	}

	if totals {
		lines = append(lines, "", fmt.Sprintf("Requests   %s · %d keepalives", StatusNumber(a.Total.Requests), a.Refreshes))
		if a.Total.CacheKnown && a.Total.Input > 0 && a.Total.Complete {
			lines = append(lines, fmt.Sprintf("Cache      %.1f%% of input reused", 100*float64(a.Total.Cached)/float64(a.Total.Input)))
		}

		lines = append(lines, fmt.Sprintf("Input      %s uncached · %s cached", UsageCell(a.Total, "  Uncached"), UsageCell(a.Total, "  Cache read")))
		if a.Total.CacheWrite > 0 {
			lines = append(lines, "Writes     "+UsageCell(a.Total, "  Cache write"))
		}

		if a.Total.CostKnown {
			lines = append(lines, "Estimate   "+UsageCell(a.Total, "Est. cost")+" · API equivalent")
		}
	}

	return append(append(lines, ""), ModelTable(a, width)...)
}

// Size numeric columns from the actual counts. A model ID must never lose
// its suffix: snapshots and gateway variants often differ only at the end.
func ModelTable(a agent.Activity, width int) []string {
	names := slices.Sorted(maps.Keys(a.Models))
	slices.SortStableFunc(names, func(x, y string) int { return cmp.Compare(a.Models[y].Requests, a.Models[x].Requests) })

	keys := []string{"Total", "Without reads", "Output", "Est. cost"}
	sizes := make([]int, len(keys))
	space := width

	for i, k := range keys {
		sizes[i] = max(len(k), len(UsageCell(a.Total, k)))
		for _, u := range a.Models {
			sizes[i] = max(sizes[i], len(UsageCell(u, k)))
		}

		space -= sizes[i] + 2
	}

	var lines []string

	row := func(label string, u agent.Usage, header bool) {
		if space < 10 {
			if header {
				return
			}

			lines = append(lines, label)

			for _, k := range keys {
				v := UsageCell(u, k)
				lines = append(lines, "  "+k+strings.Repeat(" ", max(1, width-2-len(k)-len(v)))+v)
			}

			return
		}

		if ansi.StringWidth(label) > space {
			lines = append(lines, label)
			label = ""
		}

		line := label + strings.Repeat(" ", space-ansi.StringWidth(label))

		for i, k := range keys {
			value := k
			if !header {
				value = UsageCell(u, k)
			}

			line += fmt.Sprintf("  %*s", sizes[i], value)
		}

		lines = append(lines, line)
	}
	row("Model", agent.Usage{}, true)

	for _, name := range names {
		row(strings.Join(strings.Fields(strings.Map(Clean, name)), " "), a.Models[name], false)
	}

	if len(names) > 0 {
		lines = append(lines, strings.Repeat("─", width))
	}

	row("All models", a.Total, false)

	return lines
}
