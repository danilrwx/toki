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
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/terminal"
	"github.com/danilrwx/toki/internal/theme"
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
	return !c.operation.draftOnly() && c.picker == "" && c.editIndex == 0 && (strings.HasPrefix(c.editor.Value(), "/model ") || strings.HasPrefix(c.editor.Value(), "/models "))
}

func (c *choiceList) menuStart(n int) int { return min(max(0, c.selected-n/2), len(c.menu)-n) }

func (c *chat) View() string {
	screen := c.viewScreen()

	p, transparent, mono := c.displayPalette(), c.cfg.UI.TransparentBackground, c.appearance.Monochrome
	if e := c.look; e != nil {
		p, transparent, mono = e.cfg.Palette, e.cfg.UI.TransparentBackground, e.cfg.UI.Appearance.Monochrome
	} else {
		screen = c.flashLine(screen)
	}

	if c.cfg.NoColor || mono {
		return ansi.Strip(screen)
	}

	if p != nil {
		return terminal.RenderTheme(*p, screen, c.width, transparent)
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

func (c *chat) inputLine(text string) string {
	if text == "" {
		return ""
	}

	box := c.inputSurface()

	return strings.Repeat(" ", box.Left) + ansi.Truncate(text, max(1, box.Width-box.Left-box.Right), "…")
}

func (c *chat) viewScreen() string {
	if c.drag != nil {
		return c.drag.highlight()
	}

	if c.width < 12 || c.height < 5 {
		return "tk"
	}

	if c.keyboardTest != "" {
		return panelScreen("Keyboard test", []string{c.keyboardTest, "Shortcuts do not run during this test."}, "Esc Back", c.width, c.height)
	}

	switch c.activeOverlay() {
	case routeOverlay:
		return c.routeView()
	case taskOverlay:
		return c.taskView()
	case diagOverlay:
		return c.diagView()
	case asideOverlay:
		return c.btw.view(c.width, c.height)
	case appearanceOverlay:
		return c.appearanceView()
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

		if c.skillsPanel() {
			return c.skillsView()
		}

		if c.settingsPanel() {
			return c.settingsView()
		}
	case queueOverlay: // Draw inline above the composer.
	}

	return c.chatScreen(&c.transcript, false)
}

func (c *chat) chatScreen(history *transcript, readOnly bool) string {
	var rows []string

	asideHeight := 0
	top := c.height - c.statusRows()

	var hints []string
	if readOnly {
		hints = c.agentChatHints()
		top -= len(hints)
	} else {
		asideHeight = c.asideRows(c.inputAreaRows())
		top = c.inputAreaTop() - asideHeight
	}

	switch height := history.visibleRows(); {
	case !readOnly && c.showMascot():
		rows = append(rows, c.mascot(top))
	case height > 0:
		v := history.view
		v.Height = height

		rows = append(rows, strings.Split(v.View(), "\n")...)
		if !history.view.AtBottom() {
			rows = append(rows, terminal.Dim.Render(ansi.Truncate("↓ Ctrl+End · latest", c.width, "…")))
		}

		for len(rows) < top {
			rows = append(rows, "")
		}
	default:
		rows = make([]string, top)
	}

	if readOnly {
		return c.finishChatScreen(append(rows, hints...))
	}

	if asideHeight > 0 {
		rows = append(rows, c.btw.preview(c.width, asideHeight)...)
	}

	searchFrame := c.searchBorders() > 0
	if searchFrame {
		rows = append(rows, panelTop("Search · "+searchKinds[c.searchFilter], c.width))
	}

	if n := c.visible(); n > 0 {
		visible := c.visibleChoices(n)
		for _, row := range visible {
			if row.index < 0 {
				rows = append(rows, row.title(c.width))
				continue
			}

			item := c.menu[row.index]

			label := strings.Map(terminal.Clean, item.value)
			if c.modelMenu() {
				label = modelLabel(item)
			} else if c.kind == "skills" {
				label = c.skillLabel(item)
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

			name := panelSelection(label, row.index == c.selected)

			if searchFrame {
				rows = append(rows, panelRow(name, c.width))
			} else {
				if item.detail != "" {
					name += terminal.Dim.Render("  " + item.detail)
				}

				if c.modelMenu() {
					name = columns(name, c.modelRate(label), c.width)
				}

				rows = append(rows, ansi.Truncate(name, c.width, "…"))
			}
		}

		if len(visible) < n {
			rows = append(rows, "")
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

		count := min(len(pending)+len(c.queue), 4, max(1, h-1))
		if both {
			count = min(h, max(2, count))
		}

		show := func(label string, color lipgloss.ANSIColor, items []queuedInput, n int) {
			hidden := len(items) - n
			for i, item := range items[hidden:] {
				prefix := label + ": "
				if i == 0 && hidden > 0 {
					prefix += fmt.Sprintf("(+%d) ", hidden)
				}

				line := terminal.Accent.Foreground(color).Render("• "+prefix) + queueItemText(item)
				rows = append(rows, c.inputLine(line))
			}
		}

		if both && h == 1 {
			rows = append(rows, c.inputLine(ink(cyan, fmt.Sprintf("• Steering: %d", len(pending)))+" · "+ink(gold, fmt.Sprintf("Queued: %d", len(c.queue)))))
		} else {
			n := min(len(pending), max((count+1)/2, count-len(c.queue)))
			show("Steering", cyan, pending, n)
			show("Queued", gold, c.queue, count-n)
		}

		if h > count {
			rows = append(rows, c.inputLine(terminal.Marker.Render("• Alt+↑")+terminal.Dim.Render(" manage pending messages")))
		}
	}

	if c.activityRows() > 0 {
		label, _ := c.activityLine(-1)
		rows = append(rows, c.inputLine(label))
	}

	rows = append(rows, c.ibisView()...)

	box := c.inputSurface()
	if box.Top {
		rows = append(rows, box.Rule())
		box.Top = false
	}

	hint := c.inputLine(c.editorHint())
	if len(c.images) > 0 && hint != "" {
		rows = append(rows, hint)
		hint = ""
	}

	rows = append(rows, box.Frame(strings.Split(c.editor.View(), "\n")))
	if hint != "" {
		rows = append(rows, hint)
	}

	return c.finishChatScreen(rows)
}

func (c *chat) agentChatHints() []string {
	back := "Esc Agents"
	if c.taskPanel != nil && c.taskPanel.fromMain {
		back = "Esc Main chat"
	}

	shortcuts := back + " · Alt+←/→ Switch · Ctrl+O Tools · Ctrl+N/P Line · Ctrl+D/U Half page · Ctrl+F/B Page"

	box := c.inputSurface()
	width := max(1, box.Width-box.Left-box.Right)
	lines := strings.Split(ansi.Wrap(menuHint(shortcuts, len(shortcuts)*2), width, ""), "\n")
	lines = lines[:min(len(lines), max(1, c.height-c.statusRows()-2))]

	for i, line := range lines {
		lines[i] = c.inputLine(line)
	}

	return lines
}

func (c *chat) finishChatScreen(rows []string) string {
	if c.statusRows() > 0 {
		rows = append(rows, c.status())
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
	return styledStats(agent.ReplyStats{Elapsed: elapsed, Request: stats.Request, Turn: stats.Turn}, theme.Appearance{})
}

func styledStats(r agent.ReplyStats, a theme.Appearance) string {
	if a.HideStats {
		return ""
	}

	var fields []string
	if !a.HideDuration {
		fields = append(fields, terminal.Dim.Render(max(time.Second, r.Elapsed.Round(time.Second)).String()))
	}

	u := r.Request
	if u.Complete {
		var tokens []string

		if !a.HideInput {
			in := ink(blue, "↑"+freshTokens(u)) + ink(cyan, "/"+terminal.TokenCount(u.Input))
			if a.HideFresh {
				in = ink(cyan, "↑"+terminal.TokenCount(u.Input))
			}

			tokens = append(tokens, in)
		}

		if !a.HideOutput {
			tokens = append(tokens, ink(violet, "↓"+terminal.TokenCount(u.Output)))
		}

		if len(tokens) > 0 {
			fields = append(fields, "("+strings.Join(tokens, " ")+")")
		}

		if a.CacheHit && u.CacheKnown && u.Input > 0 {
			fields = append(fields, ink(green, fmt.Sprintf("%.1f%% cache", 100*float64(u.Cached)/float64(u.Input))))
		}
	}

	text := strings.Join(fields, " ")
	if estimate := costLabel(r.Turn); !a.HideCost && estimate != "" {
		if text != "" {
			text += terminal.Dim.Render(" · ")
		}

		text += ink(gold, estimate)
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

func freshTokens(u agent.Usage) string {
	if !u.CacheKnown {
		return "—"
	}

	return terminal.TokenCount(u.Input - u.Cached)
}

func coloredTokens(u agent.Usage) string {
	return ink(blue, "↑"+freshTokens(u)) + ink(cyan, "/"+terminal.TokenCount(u.Input)) + " " + ink(violet, "↓"+terminal.TokenCount(u.Output))
}

func tokenSummary(u agent.Usage) string {
	return fmt.Sprintf("↑%s/%s ↓%s", freshTokens(u), terminal.TokenCount(u.Input), terminal.TokenCount(u.Output))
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
	return c.activityLabelAt(time.Since(c.started))
}

func (c *chat) activityLabelAt(elapsed time.Duration) string {
	var working string

	switch c.operation {
	case answering:
		if c.stopping {
			working = "Stopping…"
		} else if left := time.Until(c.retryWait.Until); left > 0 {
			reason := "Connection error"
			if c.retryWait.Status != 0 {
				reason = fmt.Sprintf("HTTP %d", c.retryWait.Status)
			}

			working = fmt.Sprintf("%s · Retry in %ds · Attempt %d/3 · Esc Cancel", reason, int(math.Ceil(left.Seconds())), c.retryWait.Attempt)
		} else {
			return c.answerLabel(elapsed)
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

	return ansi.Truncate(terminal.Marker.Render(c.activityIcon(elapsed))+" "+working, c.width, "…")
}

func (c *chat) editorView() string {
	return c.inputSurface().Frame(strings.Split(c.editor.View(), "\n"))
}

func (c *chat) editorHint() string {
	if c.toast != nil && c.toast == c.ibisNotice {
		return terminal.Accent.Render(ansi.Truncate(c.toast.text, c.width, "…"))
	}

	spacer := ""

	value := c.editor.Value()
	if c.height >= 10 && c.picker == "" && c.queuePicker == nil && !c.pasting && len(c.images) == 0 && c.editIndex == 0 && c.mention == "" {
		switch {
		case c.canSendDuringShell(value) && strings.TrimSpace(value) != "" && c.toast == nil:
			spacer = c.shellHint()
		case c.cancel == nil && strings.HasPrefix(value, "!!"):
			spacer = "Local Bash · Output stays out of chat history and model context"
		case c.cancel == nil && strings.HasPrefix(value, "!"):
			spacer = "Local Bash · Command and output shared with the model"
		case c.operation == answering && !c.stopping && strings.TrimSpace(value) != "" && !IsSlashCommand(strings.TrimSpace(value)) && !strings.HasPrefix(value, "!"):
			spacer = c.queueShortcutHint()
		case c.cancel == nil && c.cfg.KeyAction("enter") != config.SendOrSteer && strings.TrimSpace(value) != "" && !IsSlashCommand(strings.TrimSpace(value)):
			spacer = c.sendHint() + c.newlineHint()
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
		hint := "Space code: " + onOff(c.themeBackground) + " · Tab sent: " + onOff(c.themePromptBackground) + " · Shift+Tab input: " + onOff(c.themeInputBackground) + " · Enter save · Esc cancel"
		if c.cfg.NoColor || c.appearance.Monochrome {
			hint = "Colors disabled · Enter save · Esc cancel"
		}

		spacer = menuHint(hint, c.width)
	} else if c.modelMenu() && len(c.menu) > 0 {
		spacer = menuHint("Ctrl+R recap · Ctrl+D default · Enter switch · Esc cancel", c.width)
	} else if strings.HasPrefix(c.editor.Value(), settingsPrefix) {
		spacer = menuHint("Settings · ↑↓ select · Enter save · Esc back", c.width)
	} else if strings.HasPrefix(c.editor.Value(), "/resume ") {
		spacer = menuHint("Ctrl+R recap · Tab list/tree · ↑↓ select · Enter resume · Esc cancel", c.width)
	} else if c.kind == "skills" && len(c.menu) > 0 {
		spacer = menuHint(c.skillHint(), c.width)
	} else if c.picker != "" && c.picker != "search" && len(c.menu) == 0 {
		spacer = ansi.Truncate(terminal.Dim.Render(emptyChoices("prompts", value))+"   "+menuHint("Backspace Edit · Esc Back", c.width), c.width, "…")
	} else if c.picker == "prompts" {
		spacer = menuHint("Prompts · Space preview · Ctrl+F favorite · Enter insert · Esc cancel", c.width)
	} else if c.picker == "search" {
		hint := fmt.Sprintf("%s · %d/%d · Tab filter · Enter jump · F3 next · Esc back", searchKinds[c.searchFilter], c.selected+1, len(c.menu))
		if len(c.menu) == 0 {
			hint = searchKinds[c.searchFilter] + " · No matching messages · Tab filter · Esc back"
		}

		spacer = menuHint(hint, c.width)
	} else if c.picker != "" {
		spacer = menuHint(c.picker+" · ↑↓ select · Enter edit · Ctrl+S save prompt · Esc cancel", c.width)
	} else if c.editIndex != 0 {
		spacer = terminal.Dim.Render(ansi.Truncate("Edit · Enter branches here · Esc cancel", c.width, "…"))
	} else if strings.HasPrefix(c.editor.Value(), "/steer ") {
		spacer = terminal.Dim.Render(ansi.Truncate("Steer · Enter redirects this turn", c.width, "…"))
	} else if strings.HasPrefix(c.editor.Value(), "/queue ") {
		spacer = terminal.Dim.Render(ansi.Truncate("Queue · send after active turn", c.width, "…"))
	} else if strings.HasPrefix(c.editor.Value(), "/handoff ") {
		spacer = terminal.Dim.Render(ansi.Truncate("Goal · Enter generates a draft (1 request)", c.width, "…"))
	} else if (IsSlashCommand(c.editor.Value()) || c.mention != "") && len(c.menu) == 0 {
		kind := c.kind

		query := c.editor.Value()
		if c.mention != "" {
			kind = "files"

			query = strings.TrimPrefix(c.mention, "@")
			if strings.HasPrefix(query, "@") {
				kind = "chats"
				query = query[1:]
			}
		} else if _, arg, ok := strings.Cut(query, " "); ok {
			query = arg

			if kind == "" {
				kind = "options"
			}
		} else {
			kind = "commands"
		}

		spacer = ansi.Truncate(terminal.Dim.Render(emptyChoices(kind, query))+"   "+menuHint("Backspace Edit · Esc Back", c.width), c.width, "…")
	}

	if c.pasting {
		spacer = terminal.Dim.Render("Pasting…")
	} else if len(c.images) > 0 {
		label := strings.TrimSpace(imageLabel(len(c.images)))
		if c.width >= 48 && c.height >= 10 {
			if c.canSendDuringShell(value) {
				return terminal.Dim.Render(ansi.Truncate(label+" · "+c.shellHint(), c.width, "…"))
			}

			if c.operation.draftOnly() {
				return terminal.Dim.Render(ansi.Truncate(label+" · Draft only · Esc Cancel operation", c.width, "…"))
			}

			if c.operation == answering {
				label += " · " + c.shortcutLabel("/steer", config.SendOrSteer) + " Redirect · " + c.shortcutLabel("/queue", config.Queue, config.SendOrQueue) + " Queue"
			} else {
				label += " · " + c.sendHint()
			}

			label += " · Esc Remove last"
		}

		spacer = terminal.Dim.Render(ansi.Truncate(label, c.width, "…"))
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

func modelLabel(item choice) string { return singleLine(strings.TrimPrefix(item.value, "/model ")) }

func (c *chat) activityIcon(elapsed time.Duration) string {
	if c.appearance.Emoji {
		return "🤔"
	}

	if c.appearance.Static {
		return "✦"
	}

	return activityStar(elapsed)
}

func (c *chat) answerLabel(elapsed time.Duration) string {
	stats := elapsed.Truncate(time.Second).String()
	if u := c.live.Request; u.Complete && !c.appearance.HideLiveTokens {
		stats += " · " + tokenSummary(u)
	}

	star, word := c.activityIcon(elapsed), activityWord(c.started, elapsed)

	if c.appearance.HidePhrases {
		word = "Working"
	}

	label := terminal.Marker.Render(star+" "+word+"…") + terminal.Dim.Render(" ("+stats+")")

	return ansi.Truncate(label, c.width, "…")
}
