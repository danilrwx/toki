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
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/terminal"

	tea "github.com/charmbracelet/bubbletea"
)

func (c *chat) execute(text string) tea.Cmd {
	if len(c.menu) > 0 {
		text = c.menu[c.selected].value
	}

	command, arg, _ := strings.Cut(strings.TrimSpace(text), " ")

	name := canonicalCommand(command)
	switch name {
	case "/queue", "/steer", "/btw", "/handoff", "/compact":
		if c.warnSecret(c.expand(arg), name) {
			return nil
		}
	}

	c.recordSlashUsage(command, time.Now())

	if name == "/recap" {
		c.restoreDraft()

		if arg != "" {
			return c.showNotice("Usage: /recap")
		}

		return c.startRecap(true)
	}

	if name == "/compact" || name == "/context" && arg == "compact" {
		focus := ""
		if name == "/compact" {
			focus = c.expand(arg)
		}

		c.restoreDraft()

		return c.startSummary(focus)
	}

	if name == "/export" {
		if arg == "" {
			c.setInput("/export ")
			return nil
		}

		c.restoreDraft()

		format, mode, _ := strings.Cut(arg, " ")
		if mode == "" {
			mode = "conversation"
		}

		ext := map[string]string{"html": ".html", "markdown": ".md"}[format]

		path := filepath.Join(c.cfg.Paths.Project, "toki-"+time.Now().Format("20060102-150405.000")+ext)
		if err := terminal.Export(c.agent.Session(), format, mode, path, nil); err != nil {
			c.add("! " + err.Error())
		} else {
			c.add("Exported · " + filepath.Base(path))
		}

		return nil
	}

	if name == "/theme" {
		c.chooseTheme(arg)
		return nil
	}

	if name == "/settings" {
		return c.settings(arg)
	}

	if name == "/diag" {
		if c.diag == nil {
			c.add("Diagnostics are enabled only in development builds")
			return nil
		}

		c.diagOpen, c.diagOffset = true, 0

		return nil
	}

	if name == "/mcp" {
		return c.mcpMenu(arg)
	}

	if name == "/login" || name == "/logout" {
		return c.login(name, arg)
	}

	if name == "/queue" || name == "/steer" {
		if strings.HasPrefix(c.expand(arg), "!") {
			c.add("! Local Bash cannot be queued")
			return nil
		}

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

	if name == "/search" {
		query := c.expand(arg)
		c.restoreDraft()
		c.stashDraft()
		c.searchFilter = 0
		c.picker = "search"
		c.setInput(query)

		return nil
	}

	if name == "/btw" || name == "/rename" {
		if strings.TrimSpace(arg) == "" {
			if name == "/rename" {
				c.editSessionTitle()
			} else {
				c.setInput(name + " ")
			}

			return nil
		}

		value := strings.TrimSpace(c.expand(arg))
		c.restoreDraft()

		if name == "/btw" {
			return c.askAside(value)
		}

		c.renameSession(value)

		return nil
	}

	if name == "/handoff" {
		if strings.TrimSpace(arg) == "" {
			c.setInput("/handoff ")
			return nil
		}

		return c.startHandoff(c.expand(arg))
	}

	if name == "/cd" {
		path := c.expand(arg)
		c.restoreDraft()

		return c.cd(path)
	}

	if name == "/fork" && arg != "" {
		c.add("Use /handoff <goal> for a focused draft · 1 model request")
		c.setInput("/handoff " + arg)

		return nil
	}

	if name == "/resume" {
		c.setInput("/resume " + arg)

		if c.browser == nil {
			c.restoreDraft()
			c.add("No saved sessions here")
		}

		return nil
	}

	if arg == "" && name == "/effort" {
		return c.executePicker(command)
	}

	if arg == "" && (name == "/model" || name == "/skills") {
		return c.executePicker(name)
	}

	if name == "/model" {
		return c.selectModel(arg)
	}

	c.restoreDraft()

	if name == "/status" || name == "/usage" {
		return c.openStatus(arg)
	}

	if name == "/context" {
		if arg == "" || arg == "usage" || arg == "cache" || arg == "turns" {
			c.openContext(arg)
			return nil
		}

		c.contextCommand(arg)

		return nil
	}

	if name == "/profile" || name == "/keymap" || name == "/appearance" && arg != "" {
		return c.profileCommand(name, arg)
	}

	if arg != "" && name != "/skills" && name != "/effort" {
		c.add("Unexpected argument for " + name)
		return nil
	}

	switch name {
	case "/ibis":
		return c.openIbis()
	case "/tools":
		c.openTools()
	case "/jobs":
		return c.openWork(false)
	case "/agents":
		return c.openWork(true)
	case "/prompts":
		c.openGallery()
	case "/appearance":
		c.openAppearance()
	case "/statusline":
		return c.openStatuslineEditor()
	case "/archive":
		c.contextCommand("archive")
	case "/retry":
		if !c.agent.CanRetry() {
			c.add("No failed model request to retry")
			return nil
		}

		c.add("Retrying failed request")
		c.view.GotoBottom()

		return c.startAnswer(c.agent.Retry)
	case "/reload":
		return c.reload()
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
		c.openContext("cache")
	case "/new", "/fork":
		if err := c.branch(name == "/fork"); err != nil {
			c.add("! " + err.Error())
		} else if name == "/new" {
			return c.welcome()
		}
	case "/exit", "/q":
		return tea.Quit
	case "/bash":
		return c.cycleTools()
	case "/clear":
		return c.clearScreen()
	case "/help":
		var lines []string
		for _, item := range commands {
			lines = append(lines, item.value+"  "+c.commandDetail(item))
		}

		c.add(strings.Join(lines, "\n") + "\n\n@ file · @@ chat · Ctrl+R history · Ctrl+G editor · Tab edit past prompt\n" + c.shortcutLabel("", config.SendOrSteer, config.SendOrQueue) + " Send" + c.newlineHint() + "\n" + c.queueShortcutHint() + " · Alt+↑ manage queue · Ctrl+End latest · Shift+drag select\n/settings keyboard · " + c.keymapHelp() + " · Tab complete · PgUp/PgDn scroll · Alt+PgUp/PgDn jump between prompts · Esc cancel · Ctrl+D save draft and quit · Ctrl+Z suspend\n!cmd adds output to context · !!cmd stays local\nBash and MCP run without confirmation.")
	case "/session":
		c.showSession()
	case "/skills":
		skill, err := c.workspace.Instructions([]string{arg})
		if err != nil {
			c.add("! " + err.Error())
		} else {
			c.agent.AddSkill(skill)
			c.add("Skill · " + arg)
		}
	default:
		c.add("Unknown command. Type / for commands.")
	}

	return nil
}
