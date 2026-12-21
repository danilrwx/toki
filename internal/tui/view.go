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
	"net/url"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) contextWindow() (int, string) {
	m := c.cfg.Models[c.agent.Session().Alias]
	if p := c.cfg.ContextPolicy(m); !p.AllowsExtended() && p.StandardLimit > 0 && p.Window == p.StandardLimit {
		return p.Window, "standard input tier"
	}

	if m.ContextWindow > 0 {
		if m.Provider != "" && c.cfg.Providers[m.Provider].Models[m.ID].ContextWindow == 0 {
			return m.ContextWindow, "catalog"
		}

		return m.ContextWindow, "config"
	}

	return config.ReferenceWindow(m)
}

func (c *chat) contextLabel() string {
	used, estimated := c.agent.ContextSize()

	limit, _ := c.contextWindow()
	if limit <= 0 {
		if used == 0 {
			return "—"
		}

		return terminal.TokenCount(used) + " tok"
	}

	approx := ""
	if estimated || c.cfg.Models[c.agent.Session().Alias].ContextWindow == 0 {
		approx = "~"
	}

	pct := 100 * float64(used) / float64(limit)

	return fmt.Sprintf("%s%.1f%%/%s", approx, pct, terminal.TokenCount(limit))
}

func (c *chat) modelMenu() bool {
	return c.picker == "" && c.editIndex == 0 && (strings.HasPrefix(c.editor.Value(), "/model ") || strings.HasPrefix(c.editor.Value(), "/models "))
}

func (c *choiceList) menuStart(n int) int { return min(max(0, c.selected-n/2), len(c.menu)-n) }

func (c *chat) View() string {
	screen := c.flashLine(c.viewScreen())
	if c.cfg.NoColor {
		return ansi.Strip(screen)
	}

	if p := c.displayPalette(); p != nil {
		return terminal.RenderTheme(*p, screen, c.width)
	}

	return screen
}

// Keep the input area at the bottom, even when the transcript is empty.
func (c *chat) inputAreaTop() int {
	rows := c.visibleRows()
	if rows > 0 {
		rows++ // Transcript spacer.
	}

	return max(rows, c.height-c.inputAreaRows())
}

func (c *chat) viewScreen() string {
	if c.drag != nil {
		return c.drag.highlight()
	}

	if c.width < 12 || c.height < 5 {
		return "tk"
	}

	switch c.activeOverlay() {
	case galleryOverlay:
		return c.gallery.view(c.width, c.height)
	case browserOverlay:
		return c.browser.view(c.panelStatus())
	case statsOverlay:
		return c.statsPanel.view(c.width, c.height)
	case statuslineOverlay:
		return c.statuslineView()
	case noOverlay:
		if c.modelPanel() {
			return c.modelView()
		}

		if c.settingsPanel() {
			return c.settingsView()
		}
	case queueOverlay: // Draw inline above the composer.
	}

	var rows []string

	top := c.inputAreaTop()

	switch height := c.visibleRows(); {
	case c.showMascot():
		rows = append(rows, c.mascot(top))
	case height > 0:
		v := c.view
		v.Height = height

		hint := ""
		if !c.view.AtBottom() {
			hint = terminal.Dim.Render(ansi.Truncate("↓ Ctrl+End · latest", c.width, "…"))
		}

		rows = append(rows, v.View(), hint)
		for range top - height - 1 {
			rows = append(rows, "")
		}
	default:
		rows = make([]string, top)
	}

	searchFrame := c.searchBorders() > 0
	if searchFrame {
		rows = append(rows, panelTop("Search · "+searchKinds[c.searchFilter], c.width))
	}

	if n := c.visible(); n > 0 {
		start := c.menuStart(n)
		for i, item := range c.menu[start : start+n] {
			label := strings.Map(terminal.Clean, item.value)
			if c.modelMenu() {
				label = c.modelLabel(item)
			}

			if strings.HasPrefix(label, settingsPrefix) {
				key, option, sub := strings.Cut(strings.TrimPrefix(label, settingsPrefix), " ")

				label = settingLabels[key]
				if sub {
					label = option
				}
			}

			if c.picker != "" || strings.HasPrefix(c.mention, "@@") {
				label = item.detail
				if c.picker == "search" {
					label = highlightMatch(label, c.editor.Value())
				}

				item.detail = ""
			}

			name := "   " + label
			if i+start == c.selected {
				name = terminal.Marker.Render(" ❯ ") + terminal.Accent.Render(label)
			}

			if searchFrame {
				rows = append(rows, panelRow(name, c.width))
			} else {
				rows = append(rows, ansi.Truncate(name+terminal.Dim.Render("  "+item.detail), c.width, "…"))
			}
		}
	}

	if searchFrame {
		rows = append(rows, panelBottom(c.width))
	}

	if c.queuePicker != nil {
		rows = append(rows, c.queuePickerRows()...)
	} else if pending := c.steer.snapshot(); c.queuePreviewHeight(len(pending)) > 0 {
		h := c.queuePreviewHeight(len(pending))
		// Reserve space for both lists before spending a row on the hint.
		both := len(pending) > 0 && len(c.queue) > 0

		count := max(1, h-1)
		if both {
			count = min(h, max(2, count))
		}

		show := func(label string, items []queuedInput, n int) {
			hidden := len(items) - n
			for i, item := range items[hidden:] {
				prefix := label + ": "
				if i == 0 && hidden > 0 {
					prefix += fmt.Sprintf("(+%d) ", hidden)
				}

				line := terminal.Accent.Render(prefix) + queueItemText(item)
				rows = append(rows, ansi.Truncate(line, c.width, "…"))
			}
		}

		if both && h == 1 {
			rows = append(rows, ansi.Truncate(fmt.Sprintf("Steering: %d · Queued: %d", len(pending), len(c.queue)), c.width, "…"))
		} else {
			n := min(len(pending), max((count+1)/2, count-len(c.queue)))
			show("Steering", pending, n)
			show("Queued", c.queue, count-n)
		}

		if h > count {
			rows = append(rows, terminal.Dim.Render(ansi.Truncate("• Alt+↑ manage pending messages", c.width, "…")))
		}
	}

	if c.activityRows() > 0 {
		rows = append(rows, c.activityLabel())
	}

	hint := c.editorHint()
	if len(c.images) > 0 && hint != "" {
		rows = append(rows, hint)
		hint = ""
	}

	rows = append(rows, c.editor.View())
	if hint != "" {
		rows = append(rows, hint)
	}

	if c.statusRows() > 0 {
		rows = append(rows, terminal.Dim.Render(c.status()))
	}

	screen := strings.Join(rows, "\n")

	return screen + strings.Repeat("\n", max(0, c.height-1-strings.Count(screen, "\n")))
}

func turnStats(elapsed time.Duration, u agent.Usage) string {
	return max(time.Second, elapsed.Round(time.Second)).String() + tokenStats(u)
}

func replyStatsLabel(reply agent.ReplyStats) string {
	return answerStats(reply.Elapsed, agent.Stats{Request: reply.Request, Turn: reply.Turn})
}

func answerStats(elapsed time.Duration, stats agent.Stats) string {
	text := turnStats(elapsed, stats.Request)
	if estimate := costLabel(stats.Turn); estimate != "" {
		text += " · " + estimate
	}

	return text
}

func costLabel(u agent.Usage) string {
	if u.Requests == 0 || !u.CostKnown || math.IsNaN(u.Cost) || math.IsInf(u.Cost, 0) || u.Cost < 0 {
		return ""
	}

	switch {
	case u.Cost == 0:
		return "~$0"
	case u.Cost < 0.000001:
		return "<$0.000001"
	case u.Cost < 0.01:
		return fmt.Sprintf("~$%.6f", u.Cost)
	case u.Cost < 1:
		return fmt.Sprintf("~$%.4f", u.Cost)
	default:
		return fmt.Sprintf("~$%.2f", u.Cost)
	}
}

func tokenStats(u agent.Usage) string {
	if !u.Complete {
		return ""
	}

	return " (" + tokenSummary(u) + ")"
}

func tokenSummary(u agent.Usage) string {
	fresh := "—"
	if u.CacheKnown {
		fresh = terminal.TokenCount(u.Input - u.Cached)
	}

	return fmt.Sprintf("↑%s/%s ↓%s", fresh, terminal.TokenCount(u.Input), terminal.TokenCount(u.Output))
}

// The footer splits the session input by tariff. Unlike the annotation under
// a reply, the denominator is cache reads only, not the entire input.
func usageFooter(u agent.Usage) string {
	if u.Requests == 0 || !u.Complete || !u.CacheKnown {
		return ""
	}

	return fmt.Sprintf("Σ ↑%s/%s ↓%s", terminal.TokenCount(u.Input-u.Cached), terminal.TokenCount(u.Cached), terminal.TokenCount(u.Output))
}

var activityWords = [...]string{
	"Fluffing feathers", "Brewing matcha", "Pecking at bugs", "Doing bird things",
	"Sharpening beak", "Folding origami", "Nesting functions", "Consulting the flock",
	"Stretching wings", "Raking sand", "Hatching a patch", "Asking the ducks",
	"Preening", "Watching sakura", "Sorting feathers", "Thinking in feathers",
	"Pecking around", "Seeking zen", "Hunting edge cases", "Negotiating with bugs",
	"Building a nest", "Cooking ramen", "Untangling branches", "Trusting the process",
	"Hatching ideas", "Polishing katana", "Feathering the cache", "Summoning wisdom",
	"Ruffling feathers", "Rolling sushi", "Migrating bits", "Connecting neurons",
	"Wading through", "Pouring tea", "Warming the nest", "Counting to infinity",
	"Gathering twigs", "Finding balance", "Scouting commits", "Having a moment",
	"Counting feathers", "Chasing fireflies", "Gathering tokens", "Vibing",
	"Catching bugs", "Admiring Fuji", "Chasing loose threads", "Toking",
	"Taking flight", "Digesting context", "Gliding", "Incubating a fix",
	"Feeding the chicks", "Wingin' it",
}

func activityStar(elapsed time.Duration) string {
	frames := [...]string{"·", "✧", "✦", "✶", "✦", "✧"}
	frame := int(max(0, elapsed) / (250 * time.Millisecond))

	return frames[frame%len(frames)]
}

func activityWord(start time.Time, elapsed time.Duration) string {
	// Choose a starting word per turn and keep redraws stable between rotations.
	index := start.Nanosecond()/1000 + int(max(0, elapsed)/(8*time.Second))
	return activityWords[index%len(activityWords)]
}

func (c *chat) activityLabel() string {
	var working string

	switch c.operation {
	case answering:
		if c.stopping {
			working = "Stopping…"
		} else if left := time.Until(c.retryWait.Until); left > 0 {
			working = fmt.Sprintf("HTTP %d · Retry in %ds · Attempt %d/3 · Esc Cancel", c.retryWait.Status, int(math.Ceil(left.Seconds())), c.retryWait.Attempt)
		} else {
			elapsed := time.Since(c.started)

			stats := elapsed.Truncate(time.Second).String()
			if u := c.live.Request; u.Complete {
				stats += " · " + tokenSummary(u)
			}

			label := terminal.Marker.Render(activityStar(elapsed)+" "+activityWord(c.started, elapsed)+"…") + terminal.Dim.Render(" ("+stats+")")

			return ansi.Truncate(label, c.width, "…")
		}
	case runningShell:
		working = "Local Bash · Esc cancel"
	case refreshingCache:
		working = "Cache refresh · Esc cancel"
	case askingAside:
		working = "Side question · Esc cancel"
	case compacting:
		working = "Summarizing context · Esc cancel"
	case generatingBrief:
		working = "Handoff · Esc cancel"
	}

	return terminal.Marker.Render("•") + " " + ansi.Truncate(working, c.width-2, "…")
}

func (c *chat) editorHint() string {
	spacer := ""

	value := c.editor.Value()
	if c.height >= 10 && c.picker == "" && c.queuePicker == nil && !c.pasting && len(c.images) == 0 && c.editIndex == 0 && c.mention == "" {
		switch {
		case c.cancel == nil && strings.HasPrefix(value, "!!"):
			spacer = "Local Bash · Output stays out of chat history and model context"
		case c.cancel == nil && strings.HasPrefix(value, "!"):
			spacer = "Local Bash · Command and output shared with the model"
		case c.operation == answering && !c.stopping && strings.TrimSpace(value) != "" && !IsSlashCommand(strings.TrimSpace(value)) && !strings.HasPrefix(value, "!"):
			spacer = "Enter Redirect this task · Ctrl+Q Queue next task"
		}

		if spacer != "" {
			return terminal.Dim.Render(ansi.Truncate(spacer, c.width, "…"))
		}
	}

	if c.cancel != nil && c.picker != "search" {
		if c.activityRows() == 0 {
			return c.activityLabel()
		}
	} else if c.themes != nil && len(c.menu) > 0 {
		hint := "↑↓ preview · Space code background: " + onOff(c.themeBackground) + " · Enter save · Esc cancel"
		if c.cfg.NoColor {
			hint = "Colors disabled · Enter save · Esc cancel"
		}

		spacer = terminal.Dim.Render(ansi.Truncate(hint, c.width, "…"))
	} else if c.modelMenu() && len(c.menu) > 0 {
		spacer = terminal.Dim.Render(ansi.Truncate("↑↓ select · Enter switch · Ctrl+D default · Esc cancel", c.width, "…"))
	} else if strings.HasPrefix(c.editor.Value(), settingsPrefix) {
		spacer = terminal.Dim.Render(ansi.Truncate("Settings · ↑↓ select · Enter save · Esc back", c.width, "…"))
	} else if strings.HasPrefix(c.editor.Value(), "/resume ") {
		spacer = terminal.Dim.Render(ansi.Truncate("Ctrl+R recap · Tab list/tree · ↑↓ select · Enter resume · Esc cancel", c.width, "…"))
	} else if c.picker == "prompts" {
		spacer = terminal.Dim.Render(ansi.Truncate("Prompts · Space preview · Ctrl+F favorite · Enter insert · Esc cancel", c.width, "…"))
	} else if c.picker == "search" {
		hint := fmt.Sprintf("%s · %d/%d · Tab filter · Enter jump · F3 next · Esc back", searchKinds[c.searchFilter], c.selected+1, len(c.menu))
		if len(c.menu) == 0 {
			hint = searchKinds[c.searchFilter] + " · No matches · Tab filter · Esc back"
		}

		spacer = terminal.Dim.Render(ansi.Truncate(hint, c.width, "…"))
	} else if c.picker != "" {
		spacer = terminal.Dim.Render(ansi.Truncate(c.picker+" · ↑↓ select · Enter edit · Ctrl+S save prompt · Esc cancel", c.width, "…"))
	} else if c.editIndex != 0 {
		spacer = terminal.Dim.Render(ansi.Truncate("Edit · Enter branches here · Esc cancel", c.width, "…"))
	} else if strings.HasPrefix(c.editor.Value(), "/steer ") {
		spacer = terminal.Dim.Render(ansi.Truncate("Steer · Enter redirects this turn", c.width, "…"))
	} else if strings.HasPrefix(c.editor.Value(), "/queue ") {
		spacer = terminal.Dim.Render(ansi.Truncate("Queue · send after active turn", c.width, "…"))
	} else if strings.HasPrefix(c.editor.Value(), "/handoff ") {
		spacer = terminal.Dim.Render(ansi.Truncate("Goal · Enter generates a draft (1 request)", c.width, "…"))
	} else if (IsSlashCommand(c.editor.Value()) || c.mention != "") && len(c.menu) == 0 {
		spacer = terminal.Dim.Render("No matches")
	}

	if c.pasting {
		spacer = terminal.Dim.Render("Pasting…")
	} else if len(c.images) > 0 {
		label := strings.TrimSpace(imageLabel(len(c.images)))
		if c.width >= 48 && c.height >= 10 {
			if c.operation == answering {
				label += " · Enter Redirect · Ctrl+Q Queue"
			} else {
				label += " · Enter Send"
			}

			label += " · Esc Remove last"
		}

		spacer = terminal.Dim.Render(ansi.Truncate("  "+label, c.width, "…"))
	}

	if c.toast != nil && len(c.images) == 0 && !c.pasting && c.height >= 8 {
		return terminal.Accent.Render(ansi.Truncate(c.toast.text, c.width, "…"))
	}

	return spacer
}

func (c *chat) hintRows() int {
	if c.editorHint() != "" {
		return 1
	}

	return 0
}

func (c *chat) modelLabel(item choice) string {
	alias := strings.TrimPrefix(item.value, "/model ")
	label := singleLine(alias)

	if m, ok := c.cfg.Models[alias]; ok && c.sharesChat(m) {
		label = shareModelAction + label
		if u, err := url.Parse(m.URL); err == nil && u.Host != "" {
			label += " (" + strings.Map(terminal.Clean, u.Host) + ")"
		}
	}

	return label
}
