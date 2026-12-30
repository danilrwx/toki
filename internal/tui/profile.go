// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/config"
)

func profileChoices(command string) []string {
	if command == "/profile" {
		return config.ProfileNames
	}

	return append([]string{"default"}, config.ProfileNames...)
}

func (c *chat) profileCommand(command, arg string) tea.Cmd {
	if arg == "" {
		c.look = &appearanceEditor{cfg: c.cfg, profiles: true}
		if command == "/keymap" {
			c.look.selected = 2
		}

		return nil
	}

	arg = strings.ToLower(strings.TrimSpace(arg))
	if !slices.Contains(profileChoices(command), arg) {
		c.add("Usage: " + command + " " + strings.Join(profileChoices(command), "|"))
		return nil
	}

	if arg == "default" {
		arg = ""
	}

	u := c.cfg.UI

	switch command {
	case "/appearance":
		u.AppearancePreset = arg
	case "/keymap":
		u.Keymap = arg
	case "/profile":
		u.Profile = arg
	}

	return c.applyProfile(c.cfg.WithProfile(u.Profile, u.AppearancePreset, u.Keymap))
}

func (c *chat) applyProfile(next config.File) tea.Cmd {
	err := next.ValidateKeybindings()
	if err == nil {
		err = next.SaveAppearance(c.cfg)
	}

	if err != nil {
		msg := "Profile not saved · " + singleLine(err.Error())
		if c.look != nil {
			c.look.problem = msg
		} else {
			c.add("! " + msg)
		}

		return nil
	}

	c.look = nil

	u := next.UI
	visual := c.cfg.UI.AppearanceName() != u.AppearanceName()
	c.cfg = c.cfg.WithProfile(u.Profile, u.AppearancePreset, u.Keymap)

	notice := c.showNotice("Profile · " + u.ProfileName() + " · appearance " + u.AppearanceName() + " · keymap " + u.KeymapName())
	if !visual {
		return notice
	}

	c.expanded = u.ShowBash
	c.toolDetails = c.expanded && u.Appearance.DetailedTools
	c.applyAppearance()

	return tea.Batch(c.refreshGit(), notice)
}

func (e *appearanceEditor) profileRows() []appearanceRow {
	u := e.cfg.UI
	override := func(field, value string) string {
		if field == "" {
			return "default (" + value + ")"
		}

		return value
	}
	change := func(raw string, step int) string {
		current := strings.ToLower(strings.TrimSpace(raw))
		return cycle(append([]string{""}, config.ProfileNames...), current, step)
	}

	return []appearanceRow{
		{group: "Profiles", label: "Profile", value: u.ProfileName(), change: func(step int) {
			e.cfg = e.cfg.WithProfile(cycle(config.ProfileNames, u.ProfileName(), step), u.AppearancePreset, u.Keymap)
		}},
		{group: "Profiles", label: "Appearance", value: override(u.AppearancePreset, u.AppearanceName()), change: func(step int) {
			e.cfg = e.cfg.WithProfile(u.Profile, change(u.AppearancePreset, step), u.Keymap)
		}},
		{group: "Profiles", label: "Keymap", value: override(u.Keymap, u.KeymapName()), change: func(step int) {
			e.cfg = e.cfg.WithProfile(u.Profile, u.AppearancePreset, change(u.Keymap, step))
		}},
	}
}
