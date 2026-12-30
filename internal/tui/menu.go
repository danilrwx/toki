// Copyright 2026 Daniil Antoshin
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/diag"
	"github.com/danilrwx/toki/internal/terminal"
)

type choice struct{ value, detail string }

var commands = []choice{
	{"/model", "Choose a model"},
	{"/reasoning", "Choose reasoning effort"},
	{"/help", "Commands and shortcuts"},
	{"/ibis", "Jump over bugs while the agent is working"},
	{"/models", "Choose or mark a default model"},
	{"/settings", "Model, UI, shortcuts, cache and Bash environment"},
	{"/theme", "Preview and save a color theme"},
	{"/profile", "Preview UI and shortcuts · toki, pi, codex, claude"},
	{"/keymap", "Choose shortcuts independently of appearance"},
	{"/appearance", "Customize the chat or choose an appearance preset"},
	{"/statusline", "Choose and reorder status line widgets"},
	{"/login", "Sign in to a provider"},
	{"/logout", "Remove a saved credential"},
	{"/skills", "Attach or toggle a skill"},
	{"/mcp", "MCP servers and sign-in"},
	{"/resume", "Choose a saved session · Tab for all projects"},
	{"/cd", "Show or change this session’s working directory"},
	{"/prompts", "Browse reusable prompts"},
	{"/export", "Save conversation as Markdown or HTML"},
	{"/session", "Current session and model"},
	{"/retry", "Retry a failed request · no tools after execution"},
	{"/tools", "Inspect individual tool results in this chat"},
	{"/jobs", "Inspect or stop background Bash and monitors · Ctrl+B"},
	{"/agents", "Switch between subagent chats"},
	{"/search", "Find messages in this chat"},
	{"/btw", "Ask even while Toki answers · 1 request, no tools"},
	{"/reload", "Reload config, skills and MCP"},
	{"/rename", "Edit title · --reset for automatic title"},
	{"/bash", "Cycle tool detail · Ctrl+O"},
	{"/clear", "Clear screen, keep scrollback · Ctrl+L"},
	{"/new", "Start a new chat"},
	{"/fork", "Branch the current chat"},
	{"/queue", "Queue a message after this turn"},
	{"/steer", "During this turn · Enter"},
	{"/handoff", "Draft a new chat for a goal · 1 request"},
	{"/status", "Session, limits and activity by period"},
	{"/archive", "Archive older tool data and images locally · no model request"},
	{"/compact", "Summarize older messages · 1 request, no tools"},
	{"/recap", "Refresh and show the chat recap · 1 request"},
	{"/context", "Inspect history · compact, restore or auto"},
	{"/cache", "Retention, refresh estimate, hits and usage"},
	{"/effort", "Same as /reasoning"},
	{"/mouse", "Toggle wheel scrolling / native selection"},
	{"/paste", "Paste screenshot or text · Ctrl+V"},
	{"/copy", "Copy the last answer as Markdown · Alt+C"},
	{"/exit", "Quit"},
	{"/q", "Quit · same as /exit"},
}

func (c *chat) commandDetail(item choice) string {
	switch item.value {
	case "/copy":
		if c.cfg.UI.KeymapName() == "pi" {
			return item.detail + " / Ctrl+X"
		}
	case "/reasoning":
		if c.cfg.UI.KeymapName() == "pi" {
			return item.detail + " · Shift+Tab cycles"
		}
	case "/clear":
		if c.cfg.UI.KeymapName() == "pi" {
			return "Clear screen, keep scrollback"
		}
	case "/steer":
		return "During this turn · " + c.shortcutLabel("/steer", config.SendOrSteer)
	}

	return item.detail
}

func init() {
	if diag.Available {
		commands = append(commands, choice{"/diag", "Diagnostics · JSONL events · F12"})
	}
}

// IsSlashCommand checks only the first word. A second slash marks a path,
// but slashes in command arguments (such as model IDs) do not.
func IsSlashCommand(text string) bool {
	word, ok := strings.CutPrefix(text, "/")
	if !ok {
		return false
	}

	if i := strings.IndexFunc(word, unicode.IsSpace); i >= 0 {
		word = word[:i]
	}

	return !strings.Contains(word, "/")
}

func (c *chat) visible() int {
	if c.queuePicker != nil {
		return 0
	}

	return min(c.rowCount(), 6, max(0, c.height-c.editorRows()-4-c.activityRows()-c.queueHeight()-c.searchBorders()))
}
func (c *chat) setInput(text string) { c.editor.SetValue(text); c.suggest() }
func (c *chat) suggest() {
	c.menu = nil
	c.grouped = nil
	c.kind = ""
	c.effortAlias, c.effortValue = "", ""

	c.selected = 0

	text := c.editor.Value()
	if c.operation.draftOnly() {
		c.mention = ""
		return
	}

	if !c.modelMenu() {
		c.importChatID = ""
		c.importProject = ""
	}

	if !strings.HasPrefix(text, "/skills ") {
		c.skillError = ""
		c.skillInfo = nil
		c.skillNames = nil
	}

	if !strings.HasPrefix(text, "/theme ") {
		c.themes = nil
	}

	if !strings.HasPrefix(text, "/resume ") || c.picker != "" {
		c.closeBrowser()
	}

	c.mention = ""
	if c.statuslineEdit != nil {
		return
	}

	if c.picker != "" {
		c.promptMenu(text)
		return
	}

	if !IsSlashCommand(text) {
		c.filesMenu(text)

		if !strings.HasPrefix(c.mention, "@@") {
			c.sessions = nil
		}

		return
	}

	name, q, args := strings.Cut(text, " ")
	if !args || name != "/resume" {
		c.sessions = nil
	}

	if !args {
		name = strings.ToLower(name)

		for _, item := range commands {
			if item.value == "/jobs" && !c.cfg.BackgroundTasksEnabled() {
				continue
			}

			if rank(item.value, name) >= 0 {
				item.detail = c.commandDetail(item)
				c.menu = append(c.menu, item)
			}
		}

		now := time.Now()

		slices.SortStableFunc(c.menu, func(a, b choice) int {
			if n := rank(a.value, name) - rank(b.value, name); n != 0 {
				return n
			}

			return cmp.Compare(c.commandUsage[b.value].score(now), c.commandUsage[a.value].score(now))
		})

		return
	}

	if name == "/models" {
		name = "/model"
	}

	c.commandChoices(name, q, name+" ")
}

func canonicalCommand(name string) string {
	switch name {
	case "/models":
		return "/model"
	case "/reasoning":
		return "/effort"
	default:
		return name
	}
}

func (c *chat) commandChoices(name, q, prefix string) {
	name = canonicalCommand(name)

	var (
		group   func(string) string
		choices []choice
	)

	switch name {
	case "/export":
		for _, format := range []string{"markdown", "html"} {
			choices = append(choices, choice{format, "Conversation only"}, choice{format + " commands", "Include commands"}, choice{format + " full", "Include commands and tool output · may contain secrets"})
		}
	case "/context":
		if strings.HasPrefix(q, "image ") {
			return
		}

		choices = []choice{{"", "Inspect current context"}, {"usage", "Session and turn usage"}, {"cache", "Cache diagnostics"}, {"turns", "Usage per turn"}, {"compact", "Summarize older messages · 1 request"}, {"summary", "Read the saved summary"}, {"images", "List screenshots · /context image N to attach one"}, {"archive", "Same as /archive"}, {"restore", "Restore archived data and pause compaction"}, {"auto", "Resume the configured budget"}}
	case "/status":
		choices = append(choices, choice{"", "Session and limits"}, choice{"savings", "Tool output and cache savings"})
		for _, p := range terminal.Periods {
			choices = append(choices, choice{p.ID, p.Label})
		}
	case "/profile", "/keymap", "/appearance":
		for _, id := range profileChoices(name) {
			detail := ""
			if id == "default" {
				detail = "Follow profile · " + c.cfg.UI.ProfileName()
			}

			choices = append(choices, choice{id, detail})
		}
	case "/theme":
		choices = c.themeChoices()
	case "/settings":
		c.kind = "settings"
		c.settingsMenu(q)

		return
	case "/mcp":
		for id, s := range c.cfg.Servers {
			if strings.HasPrefix(s.URL, "https://") && len(s.Headers) == 0 {
				label := s.Source
				if s.OAuthSaved(id) {
					label += " · OAuth saved"
				}

				choices = append(choices, choice{"login " + id, label}, choice{"logout " + id, label})
			}

			choices = append(choices, choice{"tools " + id, s.Source})
		}
	case "/login", "/logout":
		for id, p := range c.cfg.Providers {
			if p.Auth != "none" {
				choices = append(choices, choice{id, p.LoginLabel(id)})
			}
		}
	case "/effort":
		for _, level := range c.efforts() {
			choices = append(choices, choice{level, ""})
		}
	case "/resume":
		if c.cancel != nil || c.editIndex != 0 || len(c.images) > 0 {
			return
		}

		c.sessionMenu(q, false)

		return
	case "/model":
		c.kind = "models"

		if prefix == "/model " {
			group = func(value string) string {
				id := c.cfg.Models[strings.TrimPrefix(value, prefix)].Provider
				return cmp.Or(c.cfg.Providers[id].DisplayName(id), "Other")
			}
		}

		shortcuts := make(map[string]bool, len(c.cfg.Aliases))
		for _, ref := range c.cfg.Aliases {
			shortcuts[ref] = true
		}

		for alias, m := range c.cfg.Models {
			if m.ID == "YOUR_MODEL_ID" || m.ID == "" {
				continue
			}

			if shortcuts[alias] && alias != q && alias != c.agent.Session().Alias && alias != c.cfg.Default {
				continue
			}

			label := m.ID
			if m.Provider != "" {
				label = m.Provider + "/" + m.ID
				if label == alias {
					label = ""
				}
			}

			choices = append(choices, choice{alias, label})
		}
	case "/skills":
		c.kind = "skills"
		if c.skillInfo == nil {
			names, info, err := c.workspace.AvailableInfo()

			c.skillError = ""
			if err != nil {
				c.skillError = err.Error()
				if !c.skillsPanel() {
					c.add(err.Error())
				}

				return
			}

			c.skillNames, c.skillInfo = names, info
		}

		group = func(value string) string {
			origin := c.skillInfo[strings.TrimPrefix(value, prefix)]
			if origin.Project {
				return "Project"
			}

			if origin.Plugin != "" {
				return "Plugin · " + origin.Plugin
			}

			return "Personal"
		}

		usage := c.workspace.Usage.Read()
		for _, n := range c.skillNames {
			detail := c.skillInfo[n].Description
			if u, ok := usage[n]; ok {
				detail = fmt.Sprintf("%d loads · %d chats · last %s", u.Loads, len(u.Chats), u.Last) + "  " + detail
			}

			choices = append(choices, choice{n, detail})
		}
	default:
		return
	}

	if name != "/effort" && name != "/profile" && name != "/appearance" && name != "/keymap" {
		priority := func(value string) int {
			switch name {
			case "/login", "/logout":
				switch value {
				case "openai", "openai-codex":
					return -2
				case "openai-api":
					return -1
				}
			case "/model":
				if q == "" && prefix == "/model " {
					if i := slices.Index(c.recentModels, value); i >= 0 {
						return i - 1000
					}
				}
				// Keep subscription suggestions ahead of separately billed API models.
				m := c.cfg.Models[value]
				if m.ChatGPT {
					ids := c.cfg.Providers[m.Provider].Starters
					if i := slices.Index(ids, m.ID); i >= 0 {
						return i - len(ids) - 1
					}

					return -1
				}
			}

			return 0
		}

		slices.SortFunc(choices, func(a, b choice) int {
			return cmp.Or(cmp.Compare(priority(a.value), priority(b.value)), strings.Compare(a.value, b.value))
		})
	}

	for _, item := range filter(choices, q) {
		c.menu = append(c.menu, choice{prefix + item.value, strings.Map(terminal.Clean, item.detail)})
	}

	if group != nil {
		c.groupBy(q != "", group)
	}

	selected := strings.TrimSpace(prefix + q)
	if q == "" {
		switch name {
		case "/profile":
			selected = prefix + c.cfg.UI.ProfileName()
		case "/appearance":
			if c.cfg.UI.AppearancePreset != "" {
				selected = prefix + c.cfg.UI.AppearanceName()
			}
		case "/keymap":
			if c.cfg.UI.Keymap != "" {
				selected = prefix + c.cfg.UI.KeymapName()
			}
		case "/theme":
			selected = prefix + c.currentTheme()
		case "/model":
			selected = prefix + c.agent.Session().Alias
			if prefix == settingsPrefix+"model " && c.cfg.Default != "" {
				selected = prefix + c.cfg.Default
			}
		case "/effort":
			selected = prefix + c.currentEffort()
			if prefix == settingsPrefix+"effort " {
				selected = prefix + c.configuredEffort()
			}
		}
	}

	for i, item := range c.menu {
		if item.value == selected {
			c.selected = i
		}
	}
}

func (c *chat) executePicker(name string) tea.Cmd {
	c.setInput(name + " ")

	if len(c.menu) == 0 && !c.skillsPanel() {
		c.restoreDraft()

		if name == "/model" {
			c.add("No models · use /login or /model provider/id")
		} else {
			c.add("No available skills. Use tk skills install REPO.")
		}
	}

	return nil
}

func (c *chat) toggleMouse() tea.Cmd {
	c.view.MouseWheelEnabled = !c.view.MouseWheelEnabled
	if c.view.MouseWheelEnabled {
		c.add("Wheel on · Shift+drag to select")
		return tea.EnableMouseCellMotion
	}

	c.add("Native selection · PgUp/PgDn to scroll")

	return tea.DisableMouse
}
