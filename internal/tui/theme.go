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
		c.themePromptBackground = c.cfg.UI.PromptBackground
		c.themeInputBackground = c.cfg.UI.InputBackground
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

func (c *chat) backgroundSettings() (bool, bool, bool) {
	if c.themes != nil {
		return c.themeBackground, c.themePromptBackground, c.themeInputBackground
	}

	return c.cfg.UI.CodeBackground, c.cfg.UI.PromptBackground, c.cfg.UI.InputBackground
}

func (c *chat) backgrounds() (code, prompt *theme.Palette) {
	if c.cfg.NoColor || c.cfg.UI.Appearance.Monochrome {
		return nil, nil
	}

	p := c.surfacePalette()

	shadeCode, shadePrompt, _ := c.backgroundSettings()
	if shadeCode && p == nil && strings.HasPrefix(c.cfg.UI.Appearance.Code.Fill, "#") {
		code = &c.manualFill
	}

	if shadePrompt && p == nil && strings.HasPrefix(c.cfg.UI.Appearance.User.Fill, "#") {
		prompt = &c.manualFill
	}

	if shadeCode && p != nil {
		code = p
	}

	if shadePrompt && p != nil {
		prompt = p
	}

	return code, prompt
}

func (c *chat) applyAppearance() {
	c.appearance = c.cfg.UI.Appearance
	c.noColor = c.cfg.NoColor
	c.palette = c.surfacePalette()

	c.codeBackground, c.promptBackground = c.backgrounds()
	for i := range c.thread {
		c.thread[i].columns = 0
	}

	c.reflow()
}

func (c *chat) syncBackgrounds() {
	code, prompt := c.backgrounds()
	if code != c.codeBackground || prompt != c.promptBackground || c.palette != c.surfacePalette() {
		c.applyAppearance()
	}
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

	code, prompt, input := c.backgroundSettings()
	if err := c.cfg.SaveTheme(name, code, prompt, input); err != nil {
		c.add("! Could not save theme · check the active config")
		return
	}

	c.cfg.UI.Theme, c.cfg.Palette = name, p
	c.cfg.UI.CodeBackground, c.cfg.UI.PromptBackground, c.cfg.UI.InputBackground = code, prompt, input
	c.syncBackgrounds()
	c.restoreDraft()
	c.add("Theme · " + name)
}
