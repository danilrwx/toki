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
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/agent"
)

func usageReport(total, last agent.Usage) string {
	var lines []string

	for _, part := range []struct {
		name string
		u    agent.Usage
	}{{"Last turn", last}, {"Session", total}} {
		u := part.u
		if u.Requests == 0 {
			continue
		}

		lines = append(lines, fmt.Sprintf("%s · %d responses", part.name, u.Requests))
		if !u.Complete {
			lines = append(lines, "Token usage incomplete")
			continue
		}

		lines = append(lines, fmt.Sprintf("Input %d · output %d · total %d", u.Input, u.Output, u.Input+u.Output))
		cache := "Cache — · without cache read —"

		if u.CacheKnown {
			hit := ""
			if u.Input > 0 {
				hit = fmt.Sprintf(" (%.1f%%)", 100*float64(u.Cached)/float64(u.Input))
			}

			cache = fmt.Sprintf("Cache read %d%s · fresh input %d · without cache read %d", u.Cached, hit, u.Input-u.Cached, u.Input-u.Cached+u.Output)
		}

		if u.CacheWrite > 0 {
			cache += fmt.Sprintf(" · cache write %d", u.CacheWrite)
		}

		cost := "—"
		if u.CostKnown {
			cost = fmt.Sprintf("$%.6f", u.Cost)
		}

		label := "Estimated API cost"
		if u.ReferenceCost {
			label = "Estimated API-equivalent cost (reference rates)"
		}

		lines = append(lines, cache, label+" "+cost)
		if u.Standard.Requests+u.Extended.Requests > 0 {
			lines = append(lines, "Standard · "+tierCell(u.Standard)+" · Extended · "+tierCell(u.Extended))
		}
	}

	if len(lines) == 0 {
		return "No usage reported yet"
	}

	return strings.Join(lines, "\n")
}

type limitStyle int

const (
	limitCompact limitStyle = iota
	limitDetail
)

func (c *chat) limitLabel(now time.Time) string {
	if !c.cfg.Models[c.agent.Session().Alias].ChatGPT {
		return ""
	}

	if native := formatLimits(c.agent.Limits(), now, limitCompact); native != "" {
		return native
	}

	return formatLimits(c.codexLimits, now, limitCompact)
}

type quotaWindow struct {
	name  string
	quota agent.Quota
}

func quotaWindows(limits agent.Limits, now time.Time) []quotaWindow {
	var windows []quotaWindow

	for _, item := range []quotaWindow{{"5h", limits.FiveHour}, {"7d", limits.Weekly}} {
		q := item.quota
		if q.Seen.IsZero() || !q.Reset.IsZero() && !now.Before(q.Reset) || q.Reset.IsZero() && now.Sub(q.Seen) > 15*time.Minute {
			continue
		}

		windows = append(windows, item)
	}

	return windows
}

func remainingPercent(q agent.Quota) string {
	if q.Remaining > 0 && q.Remaining < 1 {
		return "<1%"
	}

	return fmt.Sprintf("%.0f%%", q.Remaining)
}

func formatLimits(limits agent.Limits, now time.Time, style limitStyle) string {
	var parts []string

	for _, item := range quotaWindows(limits, now) {
		q := item.quota
		pct := remainingPercent(q)

		text := item.name + " " + pct
		if style == limitDetail {
			text += " left"
			if !q.Reset.IsZero() {
				text += " · resets " + q.Reset.Local().Format("02 Jan 15:04 MST")
			}

			text += " · as of " + q.Seen.Local().Format("15:04")
		}

		parts = append(parts, text)
	}

	if len(parts) == 0 {
		return ""
	}

	if style == limitDetail {
		return "Subscription\n" + strings.Join(parts, "\n")
	}

	return strings.Join(parts, " · ") + " left"
}
