// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"strings"

	"github.com/danilrwx/toki/internal/theme"
)

func (c *chat) currentTheme() string {
	if c.cfg.UI.Theme == "" {
		return "ansi"
	}

	return c.cfg.UI.Theme
}

func (c *chat) themeChoices() []choice {
	if c.themes == nil {
		c.themeBackground = c.cfg.UI.CodeBackground
		c.themes = theme.Available(c.cfg.Paths.ThemeDir())
	}

	choices := make([]choice, 0, len(c.themes))
	for name := range c.themes {
		label := ""
		if name == c.currentTheme() {
			label = "current"
		}

		choices = append(choices, choice{name, label})
	}

	return choices
}

func (c *chat) displayPalette() *theme.Palette {
	if c.themes != nil && c.selected >= 0 && c.selected < len(c.menu) {
		if p, ok := c.themes[strings.TrimPrefix(c.menu[c.selected].value, "/theme ")]; ok {
			return p
		}
	}

	return c.cfg.Palette
}

func (c *chat) syncCodeBackground() {
	enabled := c.cfg.UI.CodeBackground
	if c.themes != nil {
		enabled = c.themeBackground
	}

	var bg *theme.Palette
	if p := c.displayPalette(); p != nil && enabled && !c.cfg.NoColor {
		bg = p
	}

	if bg == c.codeBackground {
		return
	}

	c.codeBackground = bg
	for i := range c.thread {
		c.thread[i].columns = 0
	}

	c.reflow()
}

func (c *chat) chooseTheme(name string) {
	if name == "" {
		c.setInput("/theme ")
		return
	}

	p, err := theme.Load(c.cfg.Paths.ThemeDir(), name)
	if err != nil {
		c.add("! Theme unavailable · choose another theme")
		return
	}

	bg := c.cfg.UI.CodeBackground
	if c.themes != nil {
		bg = c.themeBackground
	}

	if err := c.cfg.SaveTheme(name, bg); err != nil {
		c.add("! Could not save theme · check the active config")
		return
	}

	c.cfg.UI.Theme, c.cfg.Palette = name, p
	c.cfg.UI.CodeBackground = bg
	c.restoreDraft()
	c.add("Theme · " + name)
}
