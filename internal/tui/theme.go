// Copyright 2026 Toki contributors
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"cmp"
	"strings"

	"github.com/danilrwx/toki/internal/config"
)

func (c *chat) themeMenu(query, prefix string) {
	current := cmp.Or(c.cfg.UI.Theme, "terminal")

	var items []choice

	for _, name := range config.Themes() {
		detail := ""
		if name == current {
			detail = "✓ current"
		}

		items = append(items, choice{name, detail})
	}

	for _, item := range filter(items, query) {
		if query == "" && item.value == current {
			c.selected = len(c.menu)
		}

		c.menu = append(c.menu, choice{prefix + item.value, item.detail})
	}
}

// Preview only the highlighted choice. Closing the menu needs no rollback.
func (c *chat) displayTheme() string {
	if c.selected >= 0 && c.selected < len(c.menu) && c.picker == "" && c.editIndex == 0 {
		value := c.menu[c.selected].value
		for _, prefix := range []string{"/theme ", settingsPrefix + "theme "} {
			if name, ok := strings.CutPrefix(value, prefix); ok {
				return name
			}
		}
	}

	return c.cfg.UI.Theme
}

func (c *chat) saveTheme(name string) {
	if err := c.cfg.SaveSetting("ui", "theme", name); err != nil {
		c.add("! Settings not saved: " + err.Error())
		return
	}

	c.cfg.UI.Theme = name
}
