// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) displayStatusline() config.Statusline {
	if c.statuslineEdit != nil {
		return c.statuslineEdit.layout()
	}

	return c.cfg.UI.Statusline
}

func (c *chat) statusRows() int {
	if c.appearance.HideStatus && c.statuslineEdit == nil {
		return 0
	}

	left, right := c.displayStatusline().Widgets()
	if len(left)+len(right) == 0 {
		return 0
	}

	return 1
}

type widgetText struct{ full, compact string }

func (c *chat) statusWidget(w config.Widget) widgetText {
	text := c.widgetValue(w)
	if c.statuslineEdit == nil || text.full != "" || w == config.WidgetSession {
		return text
	}

	// Missing provider counters are not measured zeroes. Only an idle, empty
	// session is known to have no usage before its first request.
	switch w {
	case config.WidgetUsage, config.WidgetCost:
		total := c.agent.Stats().Total
		if c.cancel == nil && total.Requests == 0 && !c.agent.Session().HasTranscript() {
			if w == config.WidgetUsage {
				return widgetText{full: "Σ ↑0/0 ↓0"}
			}

			return widgetText{full: "$0"}
		}

		if w == config.WidgetUsage {
			// Without a cache breakdown show total input, not a guessed split.
			if total.Requests > 0 && total.Complete {
				return widgetText{full: "Σ ↑" + terminal.TokenCount(total.Input) + " ↓" + terminal.TokenCount(total.Output)}
			}

			return widgetText{full: "Σ —"}
		}

		return widgetText{full: "$—"}
	case config.WidgetQueue:
		return widgetText{full: "↳ 0"}
	}

	value := "—"

	switch w {
	case config.WidgetGit, config.WidgetGitDirty, config.WidgetGitDiff, config.WidgetGitSync:
		if c.checkingGit != nil {
			value = "…"
		}
	case config.WidgetLimits:
		if c.checkingLimits != nil {
			value = "…"
		}
	}

	return widgetText{full: statuslineLabels[w].name + " " + value}
}

func (c *chat) widgetValue(w config.Widget) widgetText {
	alias := c.agent.Session().Alias

	// The Git widget can be shown before the user selects a model.
	switch w {
	case config.WidgetCWD:
		path := c.cfg.Paths.Project
		if home := c.cfg.Paths.Home; home != "" {
			if rel, err := filepath.Rel(home, path); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
				path = filepath.Join("~", rel)
			}
		}

		if path != "" {
			return widgetText{path, filepath.Base(path)}
		}
	case config.WidgetSession:
		title := c.sessionTitle()
		if title.Source != agent.TitleID && !agent.PossibleSecret(title.Text) {
			return widgetText{full: ansi.Truncate(singleLine(title.Text), 32, "…")}
		}

		if c.displayStatusline().Has(config.WidgetSessionID) {
			return widgetText{}
		}

		fallthrough
	case config.WidgetSessionID:
		id := c.agent.Session().ID()
		if id != "." {
			return widgetText{full: "#" + shortSessionID(id)}
		}
	case config.WidgetGitDirty:
		return widgetText{full: c.git.dirty}
	case config.WidgetGitDiff:
		return widgetText{full: c.git.diff}
	case config.WidgetGitSync:
		return widgetText{full: c.git.sync}
	case config.WidgetQueue:
		if n := len(c.queue) + c.steer.Len(); n > 0 {
			return widgetText{full: fmt.Sprintf("↳ %d", n)}
		}
	case config.WidgetDuration:
		if c.cancel != nil {
			return widgetText{full: time.Since(c.started).Truncate(time.Second).String()}
		}
	case config.WidgetCache, config.WidgetFresh:
		sample := c.agent.Stats().Cache
		if sample.Input > 0 {
			if w == config.WidgetFresh {
				return widgetText{full: terminal.TokenCount(sample.Input-sample.Read) + " fresh"}
			}

			pct := fmt.Sprintf("%.0f%%", 100*float64(sample.Read)/float64(sample.Input))

			if c.cacheIdle(time.Now()) {
				return widgetText{pct + " cached · idle", pct + " idle"}
			}

			return widgetText{pct + " cached", pct}
		}
	case config.WidgetSpeed, config.WidgetTurnCost:
		if c.cancel == nil {
			if r, ok := c.agent.Session().LastReplyStats(); ok {
				if w == config.WidgetTurnCost {
					return widgetText{full: costLabel(r.Turn)}
				}

				if r.Elapsed > 0 && r.Turn.Complete {
					return widgetText{full: fmt.Sprintf("%.1f tok/s", float64(r.Turn.Output)/r.Elapsed.Seconds())}
				}
			}
		}
	case config.WidgetGit:
		if c.git.branch == "" {
			if c.git.worktree != "" {
				return widgetText{full: "(" + c.git.worktree + ")"}
			}

			return widgetText{}
		}

		branch := " " + c.git.branch
		if c.git.worktree != "" {
			return widgetText{full: branch + " (" + c.git.worktree + ")", compact: branch}
		}

		return widgetText{full: branch}
	case config.WidgetModel:
		if c.nextModel != nil {
			return widgetText{full: alias + " → " + c.nextModel.alias}
		}

		if alias == "" {
			return widgetText{full: "Select a model · " + c.modelShortcut() + " · /login"}
		}

		m := c.cfg.Models[alias]
		if m.Provider != "" {
			return widgetText{full: m.Provider + "/" + m.ID, compact: m.ID}
		}

		return widgetText{full: m.ID}
	default:
		if alias == "" {
			return widgetText{}
		}

		switch w {
		case config.WidgetEffort:
			return widgetText{full: c.currentEffort()}
		case config.WidgetContext:
			full := c.contextLabel()
			compact, _, _ := strings.Cut(full, "/")

			return widgetText{full, compact}
		case config.WidgetUsage:
			return widgetText{full: usageFooter(c.agent.Stats().Total)}
		case config.WidgetCost:
			return widgetText{full: costLabel(c.agent.Stats().Total)}
		case config.WidgetLimits:
			full := c.limitLabel(time.Now(), limitCompact)
			compact := strings.ReplaceAll(strings.TrimSuffix(full, " left"), " · ", " ")

			return widgetText{full, compact}
		}
	}

	return widgetText{}
}

func widgetColor(w config.Widget) lipgloss.ANSIColor {
	switch w {
	case config.WidgetModel, config.WidgetGitSync, config.WidgetSpeed:
		return cyan
	case config.WidgetEffort, config.WidgetSession, config.WidgetSessionID, config.WidgetQueue:
		return violet
	case config.WidgetGit, config.WidgetGitDiff, config.WidgetCache:
		return green
	case config.WidgetCost, config.WidgetTurnCost, config.WidgetLimits, config.WidgetGitDirty:
		return gold
	default:
		return blue
	}
}

func (c *chat) colorWidget(w config.Widget, text widgetText) widgetText {
	color := widgetColor(w)
	switch w {
	case config.WidgetCache:
		if c.cacheIdle(time.Now()) {
			color = gold
		}
	case config.WidgetContext:
		if limit, _ := c.contextWindow(); limit > 0 {
			used, _ := c.agent.ContextSize()
			color = pressureColor(100 * float64(used) / float64(limit))
		}
	case config.WidgetLimits:
		if full := c.limitLabel(time.Now(), limitColored); full != "" {
			return widgetText{full, strings.ReplaceAll(strings.TrimSuffix(full, " left"), " · ", " ")}
		}
	case config.WidgetGitDiff, config.WidgetGitSync:
		if text.full != "" && (w == config.WidgetGitDiff && c.git.diff != "" || w == config.WidgetGitSync && c.git.sync != "") {
			first, second, _ := strings.Cut(text.full, " ")

			other := red
			if w == config.WidgetGitSync {
				other = violet
			}

			return widgetText{full: ink(color, first) + " " + ink(other, second)}
		}
	}

	return widgetText{ink(color, text.full), ink(color, text.compact)}
}

func (c *chat) status() string { line, _ := c.statusAt(-1); return line }
func (c *chat) statusAt(x int) (string, config.Widget) {
	box := c.inputSurface()

	width := box.Width - box.Left - box.Right
	if x >= 0 && (x < box.Left || x >= box.Width-box.Right) {
		return "", ""
	}

	line, id := c.statusWithin(x-box.Left, width)
	if line == "" {
		return "", id
	}

	return strings.Repeat(" ", box.Left) + line, id
}

func (c *chat) statusWithin(x, width int) (string, config.Widget) {
	layout := c.displayStatusline()

	left, right := layout.Widgets()
	if c.statuslineEdit == nil && layout.Left == nil && layout.Right == nil && c.cacheIdle(time.Now()) {
		right = append(right, config.WidgetCache)
	}

	labels := make(map[config.Widget]widgetText, len(left)+len(right))

	for _, side := range [][]config.Widget{left, right} {
		for _, w := range side {
			text := c.statusWidget(w)

			text.full, text.compact = singleLine(text.full), singleLine(text.compact)
			if x < 0 && !c.cfg.NoColor && text.full != "" {
				text = c.colorWidget(w, text)
			}

			labels[w] = text
		}
	}

	sep := " · "
	if x < 0 && !c.cfg.NoColor {
		sep = terminal.Dim.Render(sep)
	}

	join := func(side []config.Widget) string {
		var parts []string

		for _, w := range side {
			if text := labels[w].full; text != "" {
				parts = append(parts, text)
			}
		}

		return strings.Join(parts, sep)
	}

	hit := func(line string) (string, config.Widget) {
		if x >= 0 {
			for i, side := range [][]config.Widget{left, right} {
				pos := 0
				if i == 1 {
					pos = width - ansi.StringWidth(join(right))
				}

				for _, id := range side {
					if text := labels[id].full; text != "" {
						end := pos + ansi.StringWidth(text)
						if x >= pos && x < end {
							return line, id
						}

						pos = end + 3
					}
				}
			}
		}

		return line, ""
	}
	fit := func() (string, bool) {
		l, r := join(left), join(right)
		gap := width - ansi.StringWidth(l) - ansi.StringWidth(r)

		switch {
		case r == "":
			return l, gap >= 0
		case gap >= 2 || (l == "" && gap >= 0):
			return l + strings.Repeat(" ", gap) + r, true
		default:
			return l + r, false
		}
	}

	if line, ok := fit(); ok {
		return hit(line)
	}

	// Shrink the title before dropping widgets. Keep the gap between sides.
	if title := labels[config.WidgetSession].full; title != "" {
		l, r := join(left), join(right)

		space := width - ansi.StringWidth(l) - ansi.StringWidth(r) + ansi.StringWidth(title)
		if l != "" && r != "" {
			space -= 2
		}

		if space >= 3 {
			labels[config.WidgetSession] = widgetText{full: ansi.Truncate(title, space, "…")}

			if line, ok := fit(); ok {
				return hit(line)
			}
		}
	}

	// Keep the model and reasoning effort visible on narrow screens.
	for _, step := range []struct {
		id      config.Widget
		compact bool
	}{
		{config.WidgetCWD, true},
		{config.WidgetCache, true},
		{config.WidgetSessionID, false},
		{config.WidgetSession, false},
		{config.WidgetSpeed, false},
		{config.WidgetGitSync, false},
		{config.WidgetGitDirty, false},
		{config.WidgetTurnCost, false},
		{config.WidgetGitDiff, false},
		{config.WidgetFresh, false},
		{config.WidgetCWD, false},
		{config.WidgetDuration, false},
		{config.WidgetQueue, false},
		{config.WidgetCache, false},
		{config.WidgetModel, true},
		{config.WidgetGit, true},
		{config.WidgetGit, false},
		{config.WidgetCost, false},
		{config.WidgetUsage, false},
		{config.WidgetContext, true},
		{config.WidgetLimits, true},
		{config.WidgetLimits, false},
		{config.WidgetContext, false},
	} {
		label := labels[step.id]
		if label.full == "" || step.compact && label.compact == "" {
			continue
		}

		if step.compact {
			labels[step.id] = widgetText{full: label.compact}
		} else {
			delete(labels, step.id)
		}

		if line, ok := fit(); ok {
			if line == "" {
				return ansi.Truncate(label.full, width, "…"), step.id
			}

			return hit(line)
		}
	}

	model, effort := labels[config.WidgetModel].full, labels[config.WidgetEffort].full
	if model == "" {
		return ansi.Truncate(effort, width, "…"), config.WidgetEffort
	}

	if space := width - ansi.StringWidth(effort) - 1; effort != "" && space >= 2 {
		short := ansi.Truncate(model, space, "…")

		id := config.WidgetModel
		if x > ansi.StringWidth(short) {
			id = config.WidgetEffort
		}

		return short + " " + effort, id
	}

	return ansi.Truncate(model, width, "…"), config.WidgetModel
}

func singleLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}

		return r
	}, s)
}

func (c *chat) clickWidget(x int) tea.Cmd {
	if c.picker != "" || c.editIndex != 0 || c.draft != nil || c.pasting {
		return nil
	}

	_, id := c.statusAt(x)
	switch id {
	case config.WidgetModel:
		return c.openModelPicker()
	case config.WidgetQueue:
		return c.key(tea.KeyMsg{Type: tea.KeyUp, Alt: true})
	}

	if c.cancel != nil {
		return nil
	}

	switch id {
	case config.WidgetEffort:
		c.stashDraft()
		return c.executePicker("/effort")
	case config.WidgetContext:
		c.openContext("")
	case config.WidgetCache, config.WidgetFresh:
		c.openContext("cache")
	case config.WidgetUsage, config.WidgetCost, config.WidgetTurnCost:
		c.openContext("usage")
	case config.WidgetLimits:
		return c.openStatus("")
	case config.WidgetSpeed:
		c.openContext("turns")
	}

	return nil
}
