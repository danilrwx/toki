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
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/agent"
)

type limitStyle int

const (
	limitCompact limitStyle = iota
	limitColored
	limitDetail
)

func (c *chat) limitLabel(now time.Time, style limitStyle) string {
	if !c.cfg.Models[c.agent.Session().Alias].ChatGPT {
		return ""
	}

	if native := formatLimits(c.agent.Limits(), now, style); native != "" {
		return native
	}

	return formatLimits(c.codexLimits, now, style)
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
		if style == limitColored {
			text = ink(pressureColor(100-q.Remaining), text)
		}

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
