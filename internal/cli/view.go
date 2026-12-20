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

	"github.com/charmbracelet/x/ansi"
)

func (c *chat) status() string {
	if c.session.Alias == "" {
		return "Select a model · Ctrl+P · /login"
	}

	m := c.cfg.Models[c.session.Alias]

	effort := c.currentEffort()

	usage := "—"

	n := c.startPrompt
	if c.cancel == nil {
		n = c.session.PromptTokens
	}

	if n > 0 {
		usage = tokenCount(n)
		if m.ContextWindow > 0 {
			usage = fmt.Sprintf("%.1f%%", 100*float64(n)/float64(m.ContextWindow))
		}
	}

	status := m.ID + " · reasoning " + effort + " · ctx " + usage
	if ansi.StringWidth(status) > c.width {
		status = c.session.Alias + " · " + effort + " · " + usage
	}

	return strings.Map(clean, status)
}

func (c *chat) View() string {
	if c.drag != nil {
		screen, _ := c.drag.render()
		return screen
	}

	if c.width < 12 || c.height < 5 {
		return "tk"
	}

	var rows []string
	if c.showMascot() {
		rows = append(rows, c.mascot())
	}

	if len(c.visibleThread()) > 0 {
		v := c.view
		v.Height = min(v.Height, v.TotalLineCount())

		hint := ""
		if !v.AtBottom() {
			hint = dim.Render(ansi.Truncate("↓ Ctrl+End · latest", c.width, "…"))
		}

		rows = append(rows, v.View(), hint)
	}

	if n := c.visible(); n > 0 {
		start := min(max(0, c.selected-n/2), len(c.menu)-n)
		for i, item := range c.menu[start : start+n] {
			label := strings.Map(clean, item.value)
			if strings.HasPrefix(label, settingsPrefix) {
				key, option, sub := strings.Cut(strings.TrimPrefix(label, settingsPrefix), " ")

				label = settingLabels[key]
				if sub {
					label = option
				}
			}

			if c.picker != "" || strings.HasPrefix(c.mention, "@@") || strings.HasPrefix(item.value, "/resume ") {
				label = item.detail
				item.detail = ""
			}

			name := "   " + label
			if i+start == c.selected {
				name = marker.Render(" ❯ ") + accent.Render(label)
			}

			rows = append(rows, ansi.Truncate(name+dim.Render("  "+item.detail), c.width, "…"))
		}
	}

	if h := c.queueHeight(); h > 0 {
		total := len(c.pending) + len(c.queue)

		count := min(total, max(1, h-1))
		for i := range count {
			label := "Steering: "

			var text string
			if i < len(c.pending) {
				text = c.pending[i]
			} else {
				label = "Queued: "
				queued := c.queue[i-len(c.pending)]
				text = imageLabel(len(queued.Images)) + queued.Text
			}

			if i == count-1 && count < total {
				label = fmt.Sprintf("%s(+%d) ", label, total-count)
			}

			line := accent.Render(label) + strings.Join(strings.Fields(strings.Map(clean, text)), " ")
			rows = append(rows, ansi.Truncate(line, c.width, "…"))
		}

		if h > count {
			rows = append(rows, dim.Render(ansi.Truncate("• Alt+↑ to edit all queued messages", c.width, "…")))
		}
	}

	spacer := ""

	if c.cancel != nil {
		working := "• Working (" + time.Since(c.started).Truncate(time.Second).String() + ")" + tokenStats(c.live)

		if c.refreshing {
			working = "• Cache refresh · Esc cancel"
		} else if c.generating {
			working = "• Handoff · Esc cancel"
		}

		label := dim.Render(ansi.Truncate(working, c.width, "…"))
		switch c.activityRows() {
		case 0:
			spacer = label
		case 1:
			rows = append(rows, label)
		default:
			rows = append(rows, label, "")
		}
	} else if strings.HasPrefix(c.editor.Value(), settingsPrefix) {
		spacer = dim.Render(ansi.Truncate("Settings · ↑↓ select · Enter apply · Esc back · no YAML writes", c.width, "…"))
	} else if c.picker != "" {
		spacer = dim.Render(ansi.Truncate(c.picker+" · ↑↓ select · Enter edit · Esc cancel", c.width, "…"))
	} else if c.editIndex != 0 {
		spacer = dim.Render(ansi.Truncate("Edit · Enter branches here · Esc cancel", c.width, "…"))
	} else if strings.HasPrefix(c.editor.Value(), "/queue ") {
		spacer = dim.Render(ansi.Truncate("Queue · send after active turn", c.width, "…"))
	} else if strings.HasPrefix(c.editor.Value(), "/handoff ") {
		spacer = dim.Render(ansi.Truncate("Goal · Enter generates a draft (1 request)", c.width, "…"))
	} else if (strings.HasPrefix(c.editor.Value(), "/") || c.mention != "") && len(c.menu) == 0 {
		spacer = dim.Render("No matches")
	}

	if c.pasting {
		spacer = dim.Render("Pasting…")
	} else if len(c.images) > 0 {
		spacer = dim.Render(ansi.Truncate(imageLabel(len(c.images))+"· Esc removes last", c.width, "…"))
	}

	rows = append(rows, c.editor.View(), spacer, dim.Render(ansi.Truncate(c.status(), c.width, "…")))

	screen := strings.Join(rows, "\n")

	return screen + strings.Repeat("\n", max(0, c.height-1-strings.Count(screen, "\n")))
}
