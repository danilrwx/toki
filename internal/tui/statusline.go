// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/config"
)

func (c *chat) displayStatusline() config.Statusline {
	if c.statuslineEdit != nil {
		return *c.statuslineEdit
	}

	return c.cfg.UI.Statusline
}

func (c *chat) statusRows() int {
	left, right := c.displayStatusline().Widgets()
	if len(left)+len(right) == 0 {
		return 0
	}

	return 1
}

type widgetText struct{ full, compact string }

func (c *chat) statusWidget(w config.Widget) widgetText {
	alias := c.agent.Session().Alias

	// The Git widget can be shown before the user selects a model.
	switch w {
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
			return widgetText{full: "Select a model · Ctrl+P · /login"}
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
			full := c.limitLabel(time.Now())
			compact := strings.ReplaceAll(strings.TrimSuffix(full, " left"), " · ", " ")

			return widgetText{full, compact}
		}
	}

	return widgetText{}
}

func (c *chat) status() string {
	left, right := c.displayStatusline().Widgets()
	labels := make(map[config.Widget]widgetText, len(left)+len(right))

	for _, side := range [][]config.Widget{left, right} {
		for _, w := range side {
			text := c.statusWidget(w)
			text.full, text.compact = singleLine(text.full), singleLine(text.compact)
			labels[w] = text
		}
	}

	join := func(side []config.Widget) string {
		var parts []string

		for _, w := range side {
			if text := labels[w].full; text != "" {
				parts = append(parts, text)
			}
		}

		return strings.Join(parts, " · ")
	}

	fit := func() (string, bool) {
		l, r := join(left), join(right)
		gap := c.width - ansi.StringWidth(l) - ansi.StringWidth(r)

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
		return line
	}

	// Keep the model and reasoning effort visible on narrow screens.
	for _, step := range []struct {
		id      config.Widget
		compact bool
	}{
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
				return ansi.Truncate(label.full, c.width, "…")
			}

			return line
		}
	}

	model, effort := labels[config.WidgetModel].full, labels[config.WidgetEffort].full
	if model == "" {
		return ansi.Truncate(effort, c.width, "…")
	}

	if space := c.width - ansi.StringWidth(effort) - 1; effort != "" && space >= 2 {
		return ansi.Truncate(model, space, "…") + " " + effort
	}

	return ansi.Truncate(model, c.width, "…")
}

func singleLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}

		return r
	}, s)
}
