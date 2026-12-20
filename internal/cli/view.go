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

func (c *chat) contextWindow() (int, string) {
	m := c.cfg.Models[c.session.Alias]
	if m.ContextWindow > 0 {
		if m.Provider != "" && c.cfg.Providers[m.Provider].Models[m.ID].ContextWindow == 0 {
			return m.ContextWindow, "catalog"
		}

		return m.ContextWindow, "config"
	}

	return referenceWindow(m)
}

func (c *chat) contextLabel() string {
	used, estimated := c.agent.ContextSize()

	limit, _ := c.contextWindow()
	if limit <= 0 {
		if used == 0 {
			return "—"
		}

		return tokenCount(used) + " tok"
	}

	approx := ""
	if estimated || c.cfg.Models[c.session.Alias].ContextWindow == 0 {
		approx = "~"
	}

	pct := 100 * float64(used) / float64(limit)

	return fmt.Sprintf("%s%.1f%%/%s", approx, pct, tokenCount(limit))
}

func (c *chat) status() string {
	if c.session.Alias == "" {
		return "Select a model · Ctrl+P · /login"
	}

	m := c.cfg.Models[c.session.Alias]

	effort := c.currentEffort()

	usage := c.contextLabel()

	name := m.ID
	if m.Provider != "" {
		name = m.Provider + "/" + m.ID
	}

	suffix := " · ctx " + usage
	status := name + " · reasoning " + effort + suffix
	compact := c.session.Alias + " · " + effort + suffix

	if limits := c.limitLabel(time.Now()); limits != "" {
		for _, left := range []string{status, compact, name + suffix, "ctx " + usage} {
			gap := c.width - ansi.StringWidth(left) - ansi.StringWidth(limits)
			if gap >= 2 {
				return strings.Map(clean, left) + strings.Repeat(" ", gap) + limits
			}
		}
	}

	if ansi.StringWidth(status) > c.width {
		status = compact
	}

	if ansi.StringWidth(status) > c.width {
		status = ansi.Truncate(c.session.Alias, max(1, c.width-ansi.StringWidth(suffix)), "…") + suffix
	}

	return strings.Map(clean, status)
}

func (c *chat) modelMenu() bool {
	return c.picker == "" && c.editIndex == 0 && strings.HasPrefix(c.editor.Value(), "/model ")
}

func (c *chat) menuStart(n int) int { return min(max(0, c.selected-n/2), len(c.menu)-n) }

func (c *chat) View() string {
	if c.drag != nil {
		screen, _ := c.drag.render()
		return screen
	}

	if c.width < 12 || c.height < 5 {
		return "tk"
	}

	if c.showMascot() {
		return c.mascot()
	}

	var rows []string

	if height := c.visibleRows(); height > 0 {
		v := c.view
		v.Height = height

		hint := ""
		if !c.view.AtBottom() {
			hint = dim.Render(ansi.Truncate("↓ Ctrl+End · latest", c.width, "…"))
		}

		rows = append(rows, v.View(), hint)
	}

	if n := c.visible(); n > 0 {
		start := c.menuStart(n)
		for i, item := range c.menu[start : start+n] {
			label := strings.Map(clean, item.value)
			if c.modelMenu() {
				label = strings.TrimPrefix(label, "/model ")
			}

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
				text = imageLabel(len(c.pending[i].Images)) + c.pending[i].Text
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

		switch c.operation {
		case refreshingCache:
			working = "• Cache refresh · Esc cancel"
		case generatingBrief:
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
	} else if c.modelMenu() && len(c.menu) > 0 {
		spacer = dim.Render(ansi.Truncate("↑↓ select · Enter or click to switch · Esc cancel", c.width, "…"))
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
