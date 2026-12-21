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

type screenSize struct{ width, height int }

type choiceList struct {
	menu        []choice
	selected    int
	panelNotice string
}

func (c *choiceList) choiceCount(size screenSize, details int) int {
	_, count := panelSize(size.width, size.height-1)
	return min(len(c.menu), count-2-details)
}

func (c *chat) choicePanel(title, query, hint string, details []string, label func(choice) string) string {
	return c.choiceList.choicePanel(c.screenSize, title, query, hint, details, label) + c.panelStatus()
}

func (c *chat) panelStatus() string {
	return terminal.Dim.Render(ansi.Truncate(c.status(), c.width, "…"))
}

// Keep selection and filtering in the existing command picker. Each choice
// occupies one line so resizing never changes the selected action.
func (c *choiceList) choicePanel(size screenSize, title, query, hint string, details []string, label func(choice) string) string {
	rows := c.choiceFrame(size, query, details)

	n := c.choiceCount(size, len(details))
	if n > 0 {
		start := c.menuStart(n)
		for i, item := range c.menu[start : start+n] {
			rows[i+1] = panelSelection(label(item), start+i == c.selected)
		}
	}

	return panelScreen(title, rows, hint, size.width, size.height-1) + "\n"
}

func (c *choiceList) choiceFrame(size screenSize, query string, details []string) []string {
	inner, count := panelSize(size.width, size.height-1)
	rows := make([]string, count)
	rows[0] = terminal.Dim.Render("Filter  ") + singleLine(query) + terminal.Marker.Render("▏")

	if c.choiceCount(size, len(details)) < 1 {
		rows[1] = terminal.Dim.Render("No matches")
	}

	if count > len(details)+2 && len(c.menu) > 0 {
		rows[count-len(details)-1] = terminal.Dim.Render(strings.Repeat("─", inner))
	}

	copy(rows[count-len(details):], details)

	return rows
}

var settingInfo = map[string]struct{ group, help string }{
	"resume":          {"General", "Off: -r lists chats, -c continues work. On: both reopen the last viewed chat."},
	"model":           {"Model", "Default for new chats. Use /model for this chat only."},
	"effort":          {"Model", "Default reasoning for the current model. Use /reasoning for this chat."},
	"mouse":           {"Interface", "Enable mouse scrolling and selection. Hold Shift for native selection."},
	"bash":            {"Interface", "Expand tool names and Bash commands. Ctrl+O changes this chat only."},
	"code_background": {"Interface", "Shade code blocks and the Copy footer. Choose a non-ANSI theme with /theme."},
	"welcome":         {"Interface", "Show the animated ibis in new chats."},
	"statusline":      {"Interface", "Choose widgets and preview the layout before saving."},
	"retention":       {"Cache", "Requested prompt cache lifetime. Auto uses the provider default."},
	"keepalive":       {"Cache", "Refresh idle prompts. Enabling this may use quota or incur charges."},
	"after":           {"Cache", "Delay before a refresh. Auto follows the retention policy."},
	"environment":     {"General", "Choose variables passed to Bash. Inheriting all may expose secrets."},
	"updates":         {"General", "Check for new versions automatically."},
	"quota":           {"General", "Refresh subscription limits through the local Codex CLI."},
	"budget":          {"Context", "Input token budget. Auto follows the context window."},
	"action":          {"Context", "Choose what happens when the budget fills. Summaries use quota."},
	"extended":        {"Context", "Allow larger contexts that may cost more per token."},
}

// Keep headings out of keyboard navigation. Drawing and mouse hit testing
// use the same visible rows, with index -1 for a heading.
type settingRow struct {
	index   int
	heading string
}

func (c *chat) settingRows() []settingRow {
	_, count := panelSize(c.width, c.height-1)
	limit := count - 3
	grouped := c.editor.Value() == settingsPrefix && limit > 1

	var rows []settingRow

	previous := ""
	selected := 0

	for i, item := range c.menu {
		if grouped {
			group := settingInfo[strings.TrimPrefix(item.value, settingsPrefix)].group
			if group != previous {
				rows = append(rows, settingRow{-1, group})
				previous = group
			}
		}

		if i == c.selected {
			selected = len(rows)
		}

		rows = append(rows, settingRow{index: i})
	}

	start := min(max(0, selected-limit/2), max(0, len(rows)-limit))

	rows = rows[start:min(len(rows), start+limit)]
	if len(rows) > 0 && rows[len(rows)-1].index < 0 {
		rows = rows[:len(rows)-1]
	}

	return rows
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

	rows := c.choiceFrame(c.screenSize, query, []string{help})
	for i, row := range c.settingRows() {
		if row.index < 0 {
			rows[i+1] = terminal.Marker.Render("─ " + row.heading)
			continue
		}

		rows[i+1] = panelSelection(settingLabel(c.menu[row.index]), row.index == c.selected)
	}

	return panelScreen(title, rows, "↑↓ Select · Space Toggle · Enter Choose · Esc Back", c.width, c.height-1) + "\n" + c.panelStatus()
}

func settingLabel(item choice) string {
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

	return fmt.Sprintf("%-21s %s", settingLabels[name], value)
}
