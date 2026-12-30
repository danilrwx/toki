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

func (c *chat) skillsPanel() bool {
	return c.kind == "skills" && c.height >= 8 && c.width >= 32 && c.editIndex == 0 && len(c.images) == 0
}

func (c *chat) skillHint() string {
	if c.cancel != nil {
		return "↑↓ Select · Esc Back"
	}

	if len(c.menu) > 0 {
		info := c.selectedSkill()
		if info.Disabled {
			return "Ctrl+T Enable · Esc Back"
		}

		if info.Plugin != "" {
			return "Ctrl+T Disable · Enter Attach · Esc Back"
		}
	}

	return "↑↓ Select · Enter Attach · Esc Back"
}

func (c *chat) skillLabel(item choice) string {
	name := strings.TrimPrefix(item.value, "/skills ")
	if c.skillInfo[name].Disabled {
		return "[disabled] " + name
	}

	return name
}

func (c *chat) skillsView() string {
	query := strings.TrimPrefix(c.editor.Value(), "/skills ")
	inner, _ := panelSize(c.width, c.height-1)
	width := 0

	for _, item := range c.menu {
		if w := ansi.StringWidth(c.skillLabel(item)); w <= inner/2 {
			width = max(width, w)
		}
	}

	help := "Filter by name or description"
	hint := c.skillHint()

	switch {
	case c.skillError != "":
		help = c.skillError
		hint = "Esc Back"
	case len(c.skillNames) == 0:
		help = "Install skills with tk skills install REPO"
		hint = "Esc Back"
	case c.cancel != nil:
		help = "Wait for the current response to finish before attaching a skill"
		hint = "↑↓ Select · Esc Back"
	case len(c.menu) > 0 && c.menu[c.selected].detail != "":
		help = c.menu[c.selected].detail
	}

	return c.choicePanel("Skills", query, hint, []string{singleLine(help)}, func(item choice) string {
		name := c.skillLabel(item)

		return name + strings.Repeat(" ", max(0, width-ansi.StringWidth(name))+2) + terminal.Dim.Render(item.detail)
	})
}

type screenSize struct{ width, height int }

type choiceList struct {
	kind        string
	menu        []choice
	grouped     []choiceRow
	selected    int
	panelNotice string
}

func emptyChoices(kind, query string) string {
	if kind == "" {
		kind = "matches"
	}

	if query == "" {
		return "No " + kind + " available"
	}

	return "No " + kind + " found for “" + singleLine(query) + "”"
}

func (c *choiceList) choiceCount(size screenSize, details int) int {
	_, count := panelSize(size.width, size.height-1)
	return min(c.rowCount(), count-2-details)
}

func (c *chat) choicePanel(title, query, hint string, details []string, label func(choice) string) string {
	return c.choiceList.choicePanel(c.screenSize, title, query, hint, details, label) + c.panelStatus()
}

func (c *chat) panelStatus() string {
	return c.status()
}

// Keep selection and filtering in the existing command picker. Each choice
// occupies one line so resizing never changes the selected action.
func (c *choiceList) choicePanel(size screenSize, title, query, hint string, details []string, label func(choice) string) string {
	rows := c.choiceFrame(size, query, details)
	if len(c.menu) == 0 && query != "" {
		hint = "Backspace Edit filter · Esc Back"
	}

	inner, _ := panelSize(size.width, size.height-1)

	n := c.choiceCount(size, len(details))
	for i, row := range c.visibleChoices(n) {
		if row.index < 0 {
			rows[i+1] = row.title(inner)
			continue
		}

		rows[i+1] = panelSelection(label(c.menu[row.index]), row.index == c.selected)
	}

	return panelScreen(title, rows, hint, size.width, size.height-1) + "\n"
}

func (c *choiceList) choiceFrame(size screenSize, query string, details []string) []string {
	inner, count := panelSize(size.width, size.height-1)
	rows := make([]string, count)
	rows[0] = terminal.Dim.Render("Filter  ") + singleLine(query) + terminal.Marker.Render("▏")

	if c.choiceCount(size, len(details)) < 1 {
		rows[1] = terminal.Dim.Render(emptyChoices(c.kind, query))
	}

	if count > len(details)+2 && len(c.menu) > 0 {
		rows[count-len(details)-1] = terminal.Dim.Render(strings.Repeat("─", inner))
	}

	copy(rows[count-len(details):], details)

	return rows
}

var settingInfo = map[string]struct{ group, help string }{
	"agent_max_cost_usd":      {"Agents", "Stop before the next request at this cost. Zero disables the limit."},
	"agent_enabled":           {"Agents", "Allow delegation from this chat."},
	"agent_background":        {"Agents", "Allow background delegation and Ctrl+B."},
	"agent_routes":            {"Agents", "Select a model, then press Ctrl+A to assign complexity levels."},
	"agent_context":           {"Agents", "Fresh: task only. Compact: add current recap. Fork: copy projected context."},
	"agent_max_parallel":      {"Agents", "Maximum concurrent children in this session."},
	"agent_max_per_turn":      {"Agents", "Maximum number of delegations per turn."},
	"agent_max_requests":      {"Agents", "Maximum model requests per child."},
	"agent_max_result_tokens": {"Agents", "Approximate token limit for a returned result."},
	"agent_max_fork_tokens":   {"Agents", "Approximate token limit for forked context."},
	"agent_timeout":           {"Agents", "Maximum time per child, including the queue."},

	"discovery":              {"General", "Choose the skill catalog for new chats. Existing messages do not change."},
	"background_on_steer":    {"General", "Move Bash or a subagent to the background on steering, or shared ! Bash when sending a prompt. Requires background support for that task."},
	"background_tasks":       {"General", "Allow background Bash and monitors. Turning this off stops all tasks and disables Ctrl+B."},
	"resume":                 {"General", "Off: -r lists chats, -c continues work. On: both reopen the last viewed chat."},
	"recap":                  {"General", "Generate a recap and short title together. Manual titles take priority. Uses model quota."},
	"autonomy":               {"General", "Persistent reviews completed work, not plain Q&A. Extra requests count toward the turn limit."},
	"model":                  {"Model", "Default for new chats. Use /model for this chat only."},
	"effort":                 {"Model", "Default reasoning for the current model. Use /reasoning for this chat."},
	"mouse":                  {"Interface", "Enable mouse scrolling and selection. Hold Shift for native selection."},
	"scroll_lines":           {"Interface", "Rows per mouse wheel event. Try 1 if your terminal scrolls too fast."},
	"bash":                   {"Interface", "Show tool call summaries by default. Ctrl+O cycles detail for this chat."},
	"transparent_background": {"Interface", "Keep the terminal background with named themes. Set opacity in the terminal."},
	"input_background":       {"Interface", "Shade the input field and add padding. Choose a non-ANSI theme with /theme."},
	"prompt_background":      {"Interface", "Shade sent messages and add padding. Choose a non-ANSI theme with /theme."},
	"code_background":        {"Interface", "Shade code blocks and the Copy footer. Choose a non-ANSI theme with /theme."},
	"ibis_shortcut":          {"Interface", "Show ↓ Toki while the agent is working. /ibis still works when this shortcut is off."},
	"keyboard":               {"Interface", "Choose message shortcuts or test what your terminal sends."},
	"welcome":                {"Interface", "Show the animated ibis in new chats."},
	"profile":                {"Interface", "Preview a profile or combine appearance and keyboard shortcuts."},
	"appearance":             {"Interface", "Preview layout, icons, colors, code, stats and notifications."},
	"statusline":             {"Interface", "Choose widgets and preview the layout before saving."},
	"retention":              {"Cache", "Requested prompt cache lifetime. Auto uses the provider default."},
	"keepalive":              {"Cache", "Refresh idle prompts. Enabling this may use quota or incur charges."},
	"after":                  {"Cache", "Delay before a refresh. Auto follows the retention policy."},
	"environment":            {"General", "Choose variables passed to Bash. Inheriting all may expose secrets."},
	"updates":                {"General", "Check for new versions automatically."},
	"quota":                  {"General", "Refresh OpenAI Codex limits using the active Toki login."},
	"budget":                 {"Context", "Input token budget. Auto follows the context window."},
	"action":                 {"Context", "Choose what happens when the budget fills. Summaries use quota."},
	"image_resolution":       {"Context", "Resize screenshots only in model requests. The journal keeps the originals. Changing this can invalidate the cached prefix."},
	"extended":               {"Context", "Allow larger contexts that may cost more per token."},
}

// Keep headings out of keyboard navigation. Drawing and mouse hit testing
// use the same visible rows, with index -1 for a heading.
type choiceRow struct {
	index   int
	heading string
	count   int
}

func (r choiceRow) title(width int) string {
	name := singleLine(r.heading)
	tail := fmt.Sprintf(" (%d) ", r.count)
	rule := strings.Repeat("─", max(0, width-ansi.StringWidth(name+tail)))

	return ansi.Truncate(terminal.Marker.Render(name)+terminal.Dim.Render(tail+rule), width, "…")
}

// Keep the first occurrence of each group and the ranking within it.
func (c *choiceList) groupBy(searching bool, group func(string) string) {
	c.grouped = nil

	var order []string

	buckets := make(map[string][]choice)

	for _, item := range c.menu {
		g := group(item.value)
		if len(buckets[g]) == 0 {
			order = append(order, g)
		}

		buckets[g] = append(buckets[g], item)
	}

	if len(order) < 2 && !searching {
		return
	}

	c.menu = c.menu[:0]
	for _, g := range order {
		c.grouped = append(c.grouped, choiceRow{-1, g, len(buckets[g])})
		for _, item := range buckets[g] {
			c.grouped = append(c.grouped, choiceRow{index: len(c.menu)})
			c.menu = append(c.menu, item)
		}
	}
}

func (c *choiceList) rowCount() int { return max(len(c.menu), len(c.grouped)) }

func (c *choiceList) visibleChoices(limit int) []choiceRow {
	if limit < 1 {
		return nil
	}

	if len(c.grouped) == 0 || limit == 1 {
		n := min(limit, len(c.menu))
		start := c.menuStart(n)

		rows := make([]choiceRow, n)
		for i := range rows {
			rows[i].index = start + i
		}

		return rows
	}

	selected := 0
	for i, r := range c.grouped {
		if r.index == c.selected {
			selected = i
			break
		}
	}

	start := min(max(0, selected-limit/2), max(0, len(c.grouped)-limit))

	rows := c.grouped[start:min(len(c.grouped), start+limit)]
	if rows[len(rows)-1].index < 0 {
		rows = rows[:len(rows)-1]
	}

	return rows
}

func (c *choiceList) selectRow(limit, row int) bool {
	rows := c.visibleChoices(limit)
	if row < 0 || row >= len(rows) || rows[row].index < 0 {
		return false
	}

	c.selected = rows[row].index

	return true
}

func (c *chat) settingsView() string {
	if strings.HasPrefix(c.editor.Value(), keyboardPrefix) {
		return c.keyboardView()
	}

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

	return c.choicePanel(title, query, "↑↓ Select · Space Toggle · Enter Choose · Esc Back", []string{help}, c.settingLabel)
}

func (c *chat) settingLabel(item choice) string {
	name, option, ok := strings.Cut(strings.TrimPrefix(item.value, settingsPrefix), " ")
	if ok {
		if name == "model" {
			if price := modelPriceLabel(c.cfg.Models[option]); price != "" {
				return singleLine(option) + "  " + item.detail + " · " + price
			}
		}

		return singleLine(option) + "  " + item.detail
	}

	value := item.detail
	switch value {
	case "on":
		value = terminal.Marker.Render("● On")
	case "off":
		value = terminal.Dim.Render("○ Off")
	}

	return fmt.Sprintf("%-21s %s", settingLabels[name], value)
}
