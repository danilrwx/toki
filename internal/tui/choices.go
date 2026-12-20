// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) settingsPanel() bool {
	return c.height >= 8 && c.width >= 32 && c.cancel == nil && c.editIndex == 0 && c.picker == "" && len(c.images) == 0 && strings.HasPrefix(c.editor.Value(), settingsPrefix)
}

// Keep selection and filtering in the existing command picker. Each choice
// occupies one line so resizing never changes the selected action.
func (c *chat) choicePanel(title, query, hint string, details []string, label func(choice) string) string {
	rows := make([]string, c.height)
	rows[0] = terminal.Accent.Render(title)
	rows[1] = "Filter: " + singleLine(query) + "▏"

	n := min(len(c.menu), c.height-4-len(details))
	if n < 1 {
		rows[2] = "No matches"
	} else {
		start := c.menuStart(n)
		for i, item := range c.menu[start : start+n] {
			text := label(item)
			if start+i == c.selected {
				rows[i+2] = terminal.Accent.Render(" ❯ " + text)
			} else {
				rows[i+2] = "   " + text
			}
		}
	}

	copy(rows[len(rows)-len(details)-2:], details)
	rows[len(rows)-2] = terminal.Dim.Render(hint)

	rows[len(rows)-1] = terminal.Dim.Render(c.status())
	for i, row := range rows {
		rows[i] = ansi.Truncate(row, c.width, "…")
	}

	return strings.Join(rows, "\n")
}

var settingInfo = map[string]struct{ group, help string }{
	"model":       {"Model", "Default for new chats. Use /model for this chat only."},
	"effort":      {"Model", "Default reasoning for the current model. Use /reasoning for this chat."},
	"mouse":       {"Interface", "Enable mouse scrolling and selection. Hold Shift for native selection."},
	"bash":        {"Interface", "Expand tool names and Bash commands. Ctrl+O changes this chat only."},
	"welcome":     {"Interface", "Show the animated ibis in new chats."},
	"statusline":  {"Interface", "Choose widgets and preview the layout before saving."},
	"retention":   {"Cache", "Requested prompt cache lifetime. Auto uses the provider default."},
	"keepalive":   {"Cache", "Refresh idle prompts. Enabling this may use quota or incur charges."},
	"after":       {"Cache", "Delay before a refresh. Auto follows the retention policy."},
	"environment": {"Privacy", "Choose variables passed to Bash. Inheriting all may expose secrets."},
	"updates":     {"Updates", "Check for new versions automatically."},
	"quota":       {"Account", "Refresh subscription limits through the local Codex CLI."},
	"budget":      {"Context", "Input token budget. Auto follows the context window."},
	"action":      {"Context", "Choose what happens when the budget fills. Summaries use quota."},
	"extended":    {"Context", "Allow larger contexts that may cost more per token."},
}

func (c *chat) settingsView() string {
	q := strings.TrimPrefix(c.editor.Value(), settingsPrefix)
	key, query, sub := strings.Cut(q, " ")

	title := "Settings · Saved to config"
	if sub {
		title = "Settings / " + settingLabels[key]
	} else {
		query = q
	}

	help := "Type to filter settings"

	if len(c.menu) > 0 {
		if !sub {
			key = strings.TrimPrefix(c.menu[c.selected].value, settingsPrefix)
		}

		help = settingInfo[key].help
	}

	if c.panelNotice != "" {
		help = c.panelNotice
	}

	return c.choicePanel(title, query, "↑↓ Select · Space Toggle · Enter Choose · Esc Back", []string{help}, func(item choice) string {
		name, option, ok := strings.Cut(strings.TrimPrefix(item.value, settingsPrefix), " ")
		if ok {
			return singleLine(option) + "  " + item.detail
		}

		value := item.detail
		switch value {
		case "on":
			value = "[x]"
		case "off":
			value = "[ ]"
		}

		return fmt.Sprintf("%-21s %-12s %s", settingLabels[name], value, settingInfo[name].group)
	})
}
