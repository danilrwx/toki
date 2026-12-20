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

package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

type choice struct{ value, detail string }

var commands = []choice{
	{"/help", "Commands and shortcuts"},
	{"/model", "Choose a model"},
	{"/models", "Choose or mark a default model"},
	{"/settings", "Model, UI, cache and Bash environment"},
	{"/login", "Sign in to a provider"},
	{"/logout", "Remove a saved credential"},
	{"/skills", "Attach a skill"},
	{"/mcp", "MCP servers and sign-in"},
	{"/resume", "Choose a saved session"},
	{"/session", "Current session and model"},
	{"/bash", "Show or hide commands · Ctrl+O"},
	{"/clear", "Move prompt to top, keep scrollback · Ctrl+L"},
	{"/new", "Start a new chat"},
	{"/fork", "Branch the current chat"},
	{"/queue", "After this turn · Ctrl+Q"},
	{"/steer", "During this turn · Enter"},
	{"/handoff", "Draft a new chat for a goal · 1 request"},
	{"/status", "Session, limits and activity by period"},
	{"/compact", "Archive old tool data, reasoning and images locally"},
	{"/context", "Inspect history · compact, restore or auto"},
	{"/cache", "Retention, refresh estimate, hits and usage"},
	{"/effort", "Choose reasoning effort"},
	{"/reasoning", "Choose reasoning effort · same as /effort"},
	{"/mouse", "Toggle wheel scrolling / native selection"},
	{"/paste", "Paste screenshot or text · Ctrl+V"},
	{"/copy", "Copy the last answer as Markdown · Alt+C"},
	{"/exit", "Quit"},
}

func (c *chat) visible() int {
	if c.queuePicker != nil {
		return 0
	}

	return min(len(c.menu), 6, max(0, c.height-c.editor.Height()-4-c.activityRows()-c.queueHeight()))
}
func (c *chat) setInput(text string) { c.editor.SetValue(text); c.suggest() }
func (c *chat) suggest() {
	c.menu = nil

	c.selected = 0

	text := c.editor.Value()

	c.mention = ""
	if c.picker != "" {
		c.promptMenu(text)
		return
	}

	if !strings.HasPrefix(text, "/") {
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
			if rank(item.value, name) >= 0 {
				c.menu = append(c.menu, item)
			}
		}

		slices.SortStableFunc(c.menu, func(a, b choice) int { return rank(a.value, name) - rank(b.value, name) })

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

	var choices []choice

	switch name {
	case "/context":
		choices = []choice{{"", "Inspect current context"}, {"compact", "Same as /compact"}, {"restore", "Restore archived data and pause compaction"}, {"auto", "Resume the configured budget"}}
	case "/status":
		choices = append(choices, choice{"", "Session and limits"})
		for _, p := range periods {
			choices = append(choices, choice{p.id, p.label})
		}
	case "/settings":
		c.settingsMenu(q)
		return
	case "/mcp":
		for id, s := range c.cfg.servers {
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
				choices = append(choices, choice{id, p.loginLabel(id)})
			}
		}
	case "/effort":
		for _, level := range c.efforts() {
			choices = append(choices, choice{level, ""})
		}
	case "/resume":
		if c.cancel != nil {
			return
		}

		c.sessionMenu(q, false)

		return
	case "/model":
		shortcuts := make(map[string]bool, len(c.cfg.Aliases))
		for _, ref := range c.cfg.Aliases {
			shortcuts[ref] = true
		}

		for alias, m := range c.cfg.Models {
			if m.ID == "YOUR_MODEL_ID" || m.ID == "" {
				continue
			}

			if shortcuts[alias] && alias != c.agent.Session().Alias && alias != c.cfg.Default {
				continue
			}

			label := m.ID
			if m.Provider != "" {
				label = m.Provider + "/" + m.ID
				if label == alias {
					label = ""
				}
			}

			if alias == c.agent.Session().Alias {
				label = strings.TrimSpace(label + " · current")
			} else if !c.agent.SameConnection(m) && c.agent.Session().Alias != "" {
				label = strings.TrimSpace(label + " · different connection")
			} else {
				label = strings.TrimSpace(label)
			}

			if alias == c.cfg.Default {
				label = strings.TrimSpace(label + " · ★ default")
			}

			choices = append(choices, choice{alias, label})
		}
	case "/skills":
		names, err := c.workspace.Available()
		if err != nil {
			c.add(err.Error())
			return
		}

		for _, n := range names {
			choices = append(choices, choice{n, ""})
		}
	default:
		return
	}

	if name != "/effort" {
		priority := func(value string) int {
			switch name {
			case "/login", "/logout":
				if value == "openai" {
					return -1
				}
			case "/model":
				// Keep subscription suggestions ahead of separately billed API models.
				m := c.cfg.Models[value]
				if m.ChatGPT {
					ids := c.cfg.Providers[m.Provider].starters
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
		c.menu = append(c.menu, choice{prefix + item.value, strings.Map(clean, item.detail)})
	}

	selected := strings.TrimSpace(prefix + q)
	if q == "" {
		switch name {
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

func (c *chat) execute(text string) tea.Cmd {
	if len(c.menu) > 0 {
		text = c.menu[c.selected].value
	}

	command, arg, _ := strings.Cut(strings.TrimSpace(text), " ")
	name := canonicalCommand(command)

	if name == "/settings" {
		return c.settings(arg)
	}

	if name == "/mcp" {
		return c.mcpMenu(arg)
	}

	if name == "/login" || name == "/logout" {
		return c.login(name, arg)
	}

	if name == "/queue" || name == "/steer" {
		if c.cancel == nil {
			c.setInput(arg)
			c.add("Idle · Enter to send")
		} else if name == "/steer" {
			c.pushSteering(c.expand(arg))
		} else {
			c.enqueue(arg)
		}

		return nil
	}

	if name == "/handoff" {
		if strings.TrimSpace(arg) == "" {
			c.setInput("/handoff ")
			return nil
		}

		return c.startHandoff(c.expand(arg))
	}

	if name == "/fork" && arg != "" {
		c.add("Use /handoff <goal> for a focused draft · 1 model request")
		c.setInput("/handoff " + arg)

		return nil
	}

	if name == "/resume" {
		if arg == "" {
			c.setInput("/resume ")

			if len(c.menu) == 0 {
				c.restoreDraft()
				c.add("No saved sessions here")
			}

			return nil
		}

		if len(c.menu) == 0 {
			return nil
		}

		c.restoreDraft()

		if err := c.resume(arg); err != nil {
			c.add("! " + err.Error())
		}

		return nil
	}

	if arg == "" && name == "/effort" {
		return c.executePicker(command)
	}

	if arg == "" && (name == "/model" || name == "/skills") {
		return c.executePicker(name)
	}

	c.restoreDraft()

	if name == "/status" || name == "/usage" {
		return c.openStatus(arg)
	}

	if name == "/context" {
		c.contextCommand(arg)
		return nil
	}

	if arg != "" && name != "/model" && name != "/skills" && name != "/effort" {
		c.add("Unexpected argument for " + name)
		return nil
	}

	switch name {
	case "/compact":
		c.contextCommand("compact")
	case "/copy", "/clip":
		return c.copyLastAnswer()
	case "/paste":
		return c.pasteClipboard()
	case "/mouse":
		return c.toggleMouse()
	case "/effort":
		if !slices.Contains(c.efforts(), arg) {
			c.add("! Unknown effort")
			return nil
		}

		label := arg

		if arg == "default" {
			arg = ""
		}

		if err := c.agent.SetEffort(arg); err != nil {
			c.add("! " + err.Error())
			return nil
		}

		c.add("Reasoning · " + label)
	case "/cache":
		c.add(c.cacheReport())
	case "/new", "/fork":
		if err := c.branch(name == "/fork"); err != nil {
			c.add("! " + err.Error())
		} else if name == "/new" {
			return c.welcome()
		}
	case "/exit":
		return tea.Quit
	case "/bash":
		c.toggleBash()
	case "/clear":
		return c.clearScreen()
	case "/help":
		var lines []string
		for _, item := range commands {
			lines = append(lines, item.value+"  "+item.detail)
		}

		c.add(strings.Join(lines, "\n") + "\n\n@ file · @@ chat · Ctrl+R history · Ctrl+G editor · Tab edit past prompt\nCtrl+Q queue · Alt+↑ manage queue · Ctrl+End latest · Shift+drag select\nEnter while working: steer · Ctrl+P models · Tab complete · ↑↓ history · PgUp/PgDn scroll · Ctrl+J newline · Esc cancel · Ctrl+D quit · Ctrl+Z suspend\nBash and MCP run without confirmation.")
	case "/session":
		c.add(fmt.Sprintf("%s · %s · %s · %d saved messages", c.agent.Session().ID(), c.agent.Session().Alias, c.cfg.Models[c.agent.Session().Alias].ID, c.agent.Session().MessageCount()))
	case "/model", "/skills":
		if name == "/model" {
			model, alias, err := c.cfg.selectModel(arg)
			if err != nil {
				c.add("! " + err.Error())
				return nil
			}

			return c.chooseModel(modelChoice{alias: alias, model: model})
		} else {
			skill, err := c.workspace.Instructions([]string{arg})
			if err != nil {
				c.add("! " + err.Error())
			} else {
				c.agent.AddSkill(skill)
				c.add("Skill · " + arg)
			}
		}
	default:
		c.add("Unknown command. Type / for commands.")
	}

	return nil
}

func (c *chat) executePicker(name string) tea.Cmd {
	c.setInput(name + " ")

	if len(c.menu) == 0 {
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
