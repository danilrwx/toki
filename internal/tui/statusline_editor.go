// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"reflect"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/config"
)

const (
	statusLeft = iota
	statusRight
	statusDisabled
)

type statuslineItem struct {
	widget  config.Widget
	enabled bool
}

// Keep the toggled row in place until focus leaves it.
type statuslineEditor struct {
	initial      config.Statusline
	groups       [3][]statuslineItem
	group, index int
	problem      string
}

func newStatuslineEditor(layout config.Statusline) *statuslineEditor {
	e := &statuslineEditor{initial: layout}

	left, right := layout.Widgets()
	for side, widgets := range [][]config.Widget{left, right} {
		for _, w := range widgets {
			e.groups[side] = append(e.groups[side], statuslineItem{w, true})
		}
	}

	for _, w := range config.StatuslineWidgets() {
		if !slices.Contains(left, w) && !slices.Contains(right, w) {
			e.groups[statusDisabled] = append(e.groups[statusDisabled], statuslineItem{widget: w})
		}
	}

	for len(e.groups[e.group]) == 0 {
		e.group++
	}

	return e
}

func (e *statuslineEditor) layout() config.Statusline {
	s := e.initial
	s.Left, s.Right = []config.Widget{}, []config.Widget{}

	for side, items := range e.groups {
		for _, item := range items {
			if !item.enabled {
				continue
			}

			if side == statusRight {
				s.Right = append(s.Right, item.widget)
			} else {
				s.Left = append(s.Left, item.widget)
			}
		}
	}

	return s
}

func (e *statuslineEditor) focus(group, index int) {
	if e.group == group && e.index == index {
		return
	}

	items := e.groups[e.group]
	item := items[e.index]

	target := e.group
	if !item.enabled {
		target = statusDisabled
	} else if e.group == statusDisabled {
		target = statusLeft
	}

	if target != e.group {
		e.groups[e.group] = slices.Delete(items, e.index, e.index+1)
		e.groups[target] = append(e.groups[target], item)
		// Keep the intended widget selected when the preceding row disappears.
		if group == e.group && index > e.index {
			index--
		}
	}

	e.group, e.index = group, index
}

func (e *statuslineEditor) nextGroup(step int, last bool) {
	group := e.group
	for {
		group = (group + step + len(e.groups)) % len(e.groups)
		if n := len(e.groups[group]); n > 0 {
			index := 0
			if last {
				index = n - 1
			}

			e.focus(group, index)

			return
		}
	}
}

func (c *chat) openStatuslineEditor() tea.Cmd {
	c.stashDraft()
	c.statuslineEdit = newStatuslineEditor(c.cfg.UI.Statusline)
	c.setInput("/statusline")

	return c.refreshPreview()
}

func (c *chat) refreshPreview() tea.Cmd {
	if c.look != nil {
		return nil
	}

	var limits tea.Cmd
	if c.displayStatusline().Has(config.WidgetLimits) {
		limits = c.refreshPreviewWidget(config.WidgetLimits)
	}

	return tea.Batch(c.refreshGit(), limits)
}

func (c *chat) statuslineKey(key string) tea.Cmd {
	e := c.statuslineEdit
	items := e.groups[e.group]
	item := &items[e.index]

	switch key {
	case "esc", "ctrl+c":
		c.statuslineEdit = nil
		if c.look == nil {
			c.restoreDraft()
		}
	case "enter":
		return c.saveStatusline()
	case "r", "R":
		layout := e.initial
		layout.Left, layout.Right = nil, nil
		c.statuslineEdit = newStatuslineEditor(layout)

		return c.refreshPreview()
	case "tab", "pgdown":
		e.nextGroup(1, false)
	case "shift+tab", "pgup":
		e.nextGroup(-1, false)
	case "up":
		if e.index > 0 {
			e.focus(e.group, e.index-1)
		} else {
			e.nextGroup(-1, true)
		}
	case "down":
		if e.index+1 < len(items) {
			e.focus(e.group, e.index+1)
		} else {
			e.nextGroup(1, false)
		}
	case "shift+up", "shift+down":
		j := e.index + 1
		if key == "shift+up" {
			j = e.index - 1
		}

		if j >= 0 && j < len(items) {
			items[e.index], items[j] = items[j], items[e.index]
			e.index = j
		}
	case " ":
		item.enabled = !item.enabled
		if item.enabled {
			return c.refreshPreviewWidget(item.widget)
		}
	case "left", "right":
		side := statusLeft
		if key == "right" {
			side = statusRight
		}

		w := item.widget

		if side != e.group {
			e.groups[e.group] = slices.Delete(items, e.index, e.index+1)
			e.group, e.index = side, len(e.groups[side])
			e.groups[side] = append(e.groups[side], statuslineItem{w, true})
		} else {
			item.enabled = true
		}

		return c.refreshPreviewWidget(w)
	}

	return nil
}

func (c *chat) refreshPreviewWidget(w config.Widget) tea.Cmd {
	if c.look != nil {
		return nil
	}

	switch w {
	case config.WidgetLimits:
		return c.pollLimits(time.Now(), 5*time.Minute)
	case config.WidgetGit, config.WidgetGitDirty, config.WidgetGitSync, config.WidgetGitDiff:
		return c.refreshGit()
	}

	return nil
}

func (c *chat) saveStatusline() tea.Cmd {
	e := c.statuslineEdit
	edit := e.layout()

	l, r := e.initial.Widgets()
	if slices.Equal(l, edit.Left) && slices.Equal(r, edit.Right) {
		edit = e.initial
	}

	if c.look != nil {
		c.look.cfg.UI.Statusline = edit
		c.statuslineEdit = nil

		return nil
	}

	changed := !reflect.DeepEqual(edit, c.cfg.UI.Statusline)

	if changed {
		next := c.cfg

		next.UI.Statusline = edit
		if err := next.SaveAppearance(c.cfg); err != nil {
			c.statuslineEdit.problem = "Status line not saved: " + singleLine(err.Error())
			return nil
		}

		c.cfg.UI.Statusline = edit
	}

	c.statuslineEdit = nil
	c.restoreDraft()

	if changed {
		return tea.Batch(c.refreshGit(), c.showNotice("Status line saved"))
	}

	return nil
}
