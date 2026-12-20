// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"slices"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/config"
)

func (c *chat) openStatuslineEditor() {
	left, right := c.cfg.UI.Statusline.Widgets()
	c.stashDraft()
	c.statuslineEdit = &config.Statusline{
		Left:  append([]config.Widget{}, left...),
		Right: append([]config.Widget{}, right...),
	}
	c.setInput("/statusline")
}

func (c *chat) statuslineMenu(selected config.Widget) {
	c.menu = c.menu[:0]
	edit := c.statuslineEdit

	for _, group := range []struct {
		label   string
		widgets []config.Widget
	}{{"Left", edit.Left}, {"Right", edit.Right}} {
		for i, w := range group.widgets {
			c.menu = append(c.menu, choice{string(w), group.label + " · " + strconv.Itoa(i+1)})
		}
	}

	for _, w := range config.StatuslineWidgets() {
		if !edit.Has(w) {
			c.menu = append(c.menu, choice{string(w), "Hidden"})
		}
	}

	c.selected = 0
	for i, item := range c.menu {
		if item.value == string(selected) {
			c.selected = i
			break
		}
	}
}

func (c *chat) statuslineKey(key string) tea.Cmd {
	switch key {
	case "esc", "ctrl+c":
		c.statuslineEdit = nil
		c.restoreDraft()
	case "enter":
		return c.saveStatusline()
	case "up":
		c.selected = (c.selected + len(c.menu) - 1) % len(c.menu)
	case "down":
		c.selected = (c.selected + 1) % len(c.menu)
	case "pgup":
		c.selected = max(0, c.selected-max(1, c.visible()))
	case "pgdown":
		c.selected = min(len(c.menu)-1, c.selected+max(1, c.visible()))
	case "left", "right", " ":
		return c.moveStatuslineWidget(key)
	}

	return nil
}

func (c *chat) moveStatuslineWidget(key string) tea.Cmd {
	w := config.Widget(c.menu[c.selected].value)
	edit := c.statuslineEdit

	var from *[]config.Widget

	i := slices.Index(edit.Left, w)
	if i >= 0 {
		from = &edit.Left
	} else if i = slices.Index(edit.Right, w); i >= 0 {
		from = &edit.Right
	}

	switch key {
	case "left", "right":
		if from != nil {
			j := i + 1
			if key == "left" {
				j = i - 1
			}

			if j >= 0 && j < len(*from) {
				(*from)[i], (*from)[j] = (*from)[j], (*from)[i]
			}
		}
	case " ":
		if from != nil {
			*from = slices.Delete(*from, i, i+1)
		}

		switch from {
		case nil:
			edit.Left = append(edit.Left, w)
		case &edit.Left:
			edit.Right = append(edit.Right, w)
		}
	}

	c.statuslineMenu(w)

	if key == " " && from == nil && w == config.WidgetGit {
		return c.refreshGit()
	}

	return nil
}

func (c *chat) saveStatusline() tea.Cmd {
	edit := c.statuslineEdit
	l, r := c.cfg.UI.Statusline.Widgets()
	changed := !slices.Equal(l, edit.Left) || !slices.Equal(r, edit.Right)

	if changed {
		if err := c.cfg.SaveSetting("ui", "statusline", edit); err != nil {
			c.add("! Status line not saved · " + err.Error())
			return nil
		}

		c.cfg.UI.Statusline = *edit
		c.add("Status line saved")
	}

	c.statuslineEdit = nil
	c.restoreDraft()

	if changed {
		return c.refreshGit()
	}

	return nil
}
