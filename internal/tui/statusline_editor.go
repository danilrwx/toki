// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"slices"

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

// Keep list positions independent of visibility until the editor is reopened.
type statuslineEditor struct {
	groups       [3][]statuslineItem
	group, index int
	problem      string
}

func newStatuslineEditor(layout config.Statusline) *statuslineEditor {
	e := &statuslineEditor{}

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

	if len(e.groups[0]) == 0 {
		e.nextGroup(1)
	}

	return e
}

func (e *statuslineEditor) layout() config.Statusline {
	s := config.Statusline{Left: []config.Widget{}, Right: []config.Widget{}}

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

func (e *statuslineEditor) nextGroup(step int) {
	for {
		e.group = (e.group + step + len(e.groups)) % len(e.groups)
		if len(e.groups[e.group]) > 0 {
			e.index = 0
			return
		}
	}
}

func (c *chat) openStatuslineEditor() {
	c.stashDraft()
	c.statuslineEdit = newStatuslineEditor(c.cfg.UI.Statusline)
	c.setInput("/statusline")
}

func (c *chat) statuslineKey(key string) tea.Cmd {
	e := c.statuslineEdit
	items := e.groups[e.group]
	item := &items[e.index]

	switch key {
	case "esc", "ctrl+c":
		c.statuslineEdit = nil
		c.restoreDraft()
	case "enter":
		return c.saveStatusline()
	case "r", "R":
		c.statuslineEdit = newStatuslineEditor(config.Statusline{})
		return c.refreshGit()
	case "tab", "pgdown":
		e.nextGroup(1)
	case "shift+tab", "pgup":
		e.nextGroup(-1)
	case "up":
		if e.index > 0 {
			e.index--
		} else {
			e.nextGroup(-1)
			e.index = len(e.groups[e.group]) - 1
		}
	case "down":
		if e.index+1 < len(items) {
			e.index++
		} else {
			e.nextGroup(1)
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
			return c.previewGit(item.widget)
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

		return c.previewGit(w)
	}

	return nil
}

func (c *chat) previewGit(w config.Widget) tea.Cmd {
	switch w {
	case config.WidgetGit, config.WidgetGitDirty, config.WidgetGitSync, config.WidgetGitDiff:
		return c.refreshGit()
	}

	return nil
}

func (c *chat) saveStatusline() tea.Cmd {
	edit := c.statuslineEdit.layout()
	l, r := c.cfg.UI.Statusline.Widgets()
	changed := !slices.Equal(l, edit.Left) || !slices.Equal(r, edit.Right)

	if changed {
		if err := c.cfg.SaveSetting("ui", "statusline", edit); err != nil {
			c.statuslineEdit.problem = "Status line not saved: " + singleLine(err.Error())
			return nil
		}

		c.cfg.UI.Statusline = edit
		c.add("Status line saved")
	}

	c.statuslineEdit = nil
	c.restoreDraft()

	if changed {
		return c.refreshGit()
	}

	return nil
}
