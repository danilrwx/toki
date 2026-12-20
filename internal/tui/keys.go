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
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) key(k tea.KeyMsg) tea.Cmd {
	c.toast = nil
	c.panelNotice = ""
	previousEscape := c.lastEscape
	c.lastEscape = time.Time{}

	if k.Type == tea.KeyCtrlZ && !k.Paste {
		return tea.Suspend
	}

	if c.renameID != "" {
		c.renameKey(k)
		return nil
	}

	// Translate list shortcuts before any modal handler consumes the key.
	if !k.Paste && !k.Alt && (k.Type == tea.KeyCtrlP || k.Type == tea.KeyCtrlN) {
		modal := c.gallery.preview != "" || c.statsPanel != nil || c.statuslineEdit != nil || c.queuePicker != nil
		if !modal && len(c.menu) == 0 {
			value := c.editor.Value()
			if c.picker != "" || c.mention != "" || c.modelMenu() || c.resumePanel() || c.settingsPanel() || c.editIndex == 0 && strings.HasPrefix(value, "/") && !strings.Contains(value, " ") {
				return nil
			}
		} else if k.Type == tea.KeyCtrlP {
			k.Type = tea.KeyUp
		} else {
			k.Type = tea.KeyDown
		}
	}

	if c.gallery.preview != "" {
		switch k.String() {
		case " ", "esc", "ctrl+c":
			c.gallery.preview = ""
		case "up":
			c.gallery.offset = max(0, c.gallery.offset-1)
		case "down":
			c.gallery.offset++
		}

		return nil
	}

	if c.statsPanel != nil {
		if !k.Paste {
			return c.statsKey(k)
		}

		return nil
	}

	if c.operation == runningShell || c.operation == generatingBrief || c.operation == compacting || c.operation == askingAside {
		if k.Type == tea.KeyEsc || k.Type == tea.KeyCtrlC {
			c.stopping = true
			c.cancel()
		}

		return nil
	}

	if c.statuslineEdit != nil {
		if !k.Paste {
			return c.statuslineKey(k.String())
		}

		return nil
	}

	if c.queuePicker != nil {
		if k.Paste || c.queuePickerKey(k.String()) {
			return nil
		}
	}

	if k.Paste {
		c.confirmation = [32]byte{}
		c.pastedShell = true
		c.editor.InsertString(c.foldPaste(string(k.Runes)))
		c.pos = len(c.history)
		c.suggest()

		return nil
	}

	if c.picker != "" && c.pickKey(k) {
		return nil
	}

	key := k.String()
	if key != "enter" && key != "ctrl+q" && key != "ctrl+enter" {
		c.confirmation = [32]byte{}
	}

	if c.modelPanel() && len(c.menu) > 0 && (key == "left" || key == "right") {
		step := 1
		if key == "left" {
			step = -1
		}

		c.cycleEffort(step)

		return nil
	}

	if (key == "f3" || key == "alt+f3") && len(c.matches) > 0 && c.picker == "" && len(c.menu) == 0 {
		step := 1
		if key == "alt+f3" {
			step = -1
		}

		c.matchPos = (c.matchPos + step + len(c.matches)) % len(c.matches)
		c.showMatch(c.matches[c.matchPos], c.matchQuery)

		return nil
	}

	if key == "alt+pgup" || key == "alt+pgdown" {
		c.jumpPrompt(key == "alt+pgdown")
		return nil
	}

	if key == "ctrl+home" {
		c.view.GotoTop()
		return nil
	}

	if key == "ctrl+end" {
		c.view.GotoBottom()
		return nil
	}

	if key == "pgup" || key == "pgdown" {
		if len(c.menu) > 0 {
			step := max(1, c.visible())
			if key == "pgup" {
				step = -step
			}

			c.selected = max(0, min(len(c.menu)-1, c.selected+step))

			return nil
		}

		var cmd tea.Cmd

		c.view, cmd = c.view.Update(k)

		return cmd
	}

	if key == "esc" && c.modelMenu() {
		c.restoreDraft()
		return nil
	}

	if key == "esc" && len(c.images) > 0 {
		c.images[len(c.images)-1] = ""
		c.images = c.images[:len(c.images)-1]

		return nil
	}

	if c.cancel != nil && (key == "esc" || key == "ctrl+c") {
		c.stopping = true
		c.cancel()

		return nil
	}

	value := c.editor.Value()

	if c.resumePanel() && len(c.menu) > 0 {
		id := strings.TrimPrefix(c.menu[c.selected].value, "/resume ")

		switch key {
		case " ":
			if value == "/resume " {
				return c.previewSession()
			}
		case "ctrl+f":
			c.refreshListing(id, c.sessionSource().TogglePin(id))
			return nil
		case "ctrl+t":
			c.renameID = id
			c.renameText = ""

			return nil
		}
	}

	if key == " " && c.settingsPanel() && value == settingsPrefix && len(c.menu) > 0 {
		switch strings.TrimPrefix(c.menu[c.selected].value, settingsPrefix) {
		case "resume", "welcome", "updates", "quota", "mouse", "bash":
			return c.execute(value)
		}
	}

	switch key {
	case "ctrl+r":
		if strings.HasPrefix(value, "/resume ") {
			return c.previewSession()
		}

		if c.cancel == nil && c.editIndex == 0 && c.draft == nil {
			c.pick("history")
		}

		return nil
	case "ctrl+g":
		if c.cancel == nil {
			return c.externalEditor()
		}

		return nil
	case "ctrl+q", "ctrl+enter":
		if c.pasting || !c.validImages() {
			return nil
		}

		expanded := c.expand(value)
		if strings.HasPrefix(strings.TrimPrefix(expanded, "/queue "), "!") {
			c.add("! Local Bash cannot be queued")
			return nil
		}

		if c.warnSecret(expanded, "queue") {
			return nil
		}

		if !strings.HasPrefix(strings.TrimSpace(value), "/") {
			c.enqueue(value)
		} else if strings.HasPrefix(value, "/queue ") {
			c.enqueue(strings.TrimPrefix(value, "/queue "))
		}

		return nil
	case "esc", "ctrl+c":
		if name, _, ok := strings.Cut(strings.TrimPrefix(value, settingsPrefix), " "); ok && strings.HasPrefix(value, settingsPrefix) && key == "esc" && c.editIndex == 0 {
			c.settingsBack(name)
			return nil
		}

		if len(c.images) > 0 {
			c.images = nil
			return nil
		}

		if c.editIndex != 0 {
			c.editIndex = 0
			c.setInput("")

			return nil
		}

		if value == "" && c.queueDraft != nil {
			c.afterDraftSent()
			return nil
		}

		if key == "esc" && value == "" && c.draft == nil && !c.pasting {
			now := time.Now()
			if now.Sub(previousEscape) < 600*time.Millisecond {
				c.pick("edit")
			} else {
				c.lastEscape = now
			}

			return nil
		}

		if value == "" && key == "ctrl+c" {
			return tea.Quit
		}

		c.restoreDraft()

		if c.editor.Value() == "" {
			c.pastes = nil
		}

		c.pos = len(c.history)

		return nil
	case "ctrl+v":
		return c.pasteClipboard()
	case "ctrl+l":
		return c.clearScreen()
	case "alt+c":
		return c.copyLastAnswer()
	case "ctrl+o":
		c.toggleBash()
		return nil
	case "ctrl+d":
		if c.modelMenu() && len(c.menu) > 0 {
			c.markDefaultModel()
			return nil
		}

		if c.cancel == nil && c.editIndex == 0 && !strings.HasPrefix(value, "/") {
			expanded := c.expand(value)
			if agent.PossibleSecret(expanded) || strings.HasPrefix(expanded, "!") || strings.HasPrefix(expanded, "/") || c.agent.Session().Alias == "" && (value != "" || len(c.images) > 0) {
				c.add("! This draft cannot be saved · clear it first")
				return nil
			}

			if c.queueDraft != nil {
				c.afterDraftSent()
				return nil
			}

			return tea.Quit
		}
	case "ctrl+p":
		if c.pasting || c.cancel != nil && c.operation != answering {
			return nil
		}

		if c.editIndex == 0 {
			if !strings.HasPrefix(value, "/") {
				c.stashDraft()
			}

			return c.executePicker("/model")
		}

		return nil
	case "up", "down":
		step := 1
		if key == "up" {
			step = -1
		}

		if n := len(c.menu); n > 0 {
			c.selected = (c.selected + step + n) % n
			return nil
		}

		if c.picker != "" {
			return nil
		}

		if value == "" && step < 0 {
			c.loadHistory()
		}

		if value == "" || c.pos < len(c.history) {
			if c.pos == len(c.history) {
				c.historyDraft = c.currentInput()
			}

			c.pos = max(0, min(len(c.history), c.pos+step))
			if c.pos < len(c.history) {
				c.setDraft(c.history[c.pos])
			} else {
				c.setDraft(c.historyDraft)
				c.historyDraft = agent.Input{}
			}

			return nil
		}
	case "alt+up":
		if !c.pasting && !c.stopping && c.picker == "" && c.editIndex == 0 {
			c.queuePicker = &queuePicker{}
			c.refreshQueuePicker()

			if len(c.queuePicker.items) == 0 {
				c.queuePicker = nil
			}
		}

		return nil
	case "tab":
		if c.modelMenu() && len(c.menu) > 0 {
			return c.key(tea.KeyMsg{Type: tea.KeyEnter})
		}

		if value == "" && c.cancel == nil && c.editIndex == 0 && len(c.images) == 0 {
			c.pick("edit")
			return nil
		}

		if c.mention != "" && len(c.menu) > 0 {
			c.completeFile()
			return nil
		}

		if strings.HasPrefix(value, settingsPrefix) {
			if len(c.menu) > 0 {
				c.setInput(c.menu[c.selected].value)
			}

			return nil
		}

		if strings.HasPrefix(value, "/resume ") {
			var id string
			if len(c.menu) > 0 {
				id = strings.TrimPrefix(c.menu[c.selected].value, "/resume ")
			}

			c.resumeTree = !c.resumeTree
			c.suggest()
			c.selectSession(id)

			return nil
		}

		if len(c.menu) > 0 {
			c.setInput(c.menu[c.selected].value + " ")
		}

		return nil
	case "enter":
		if c.pasting || !c.validImages() {
			return nil
		}

		expanded := c.expand(value)
		if strings.HasPrefix(expanded, "!") {
			return c.localBash(expanded)
		}

		if c.mention != "" && len(c.menu) > 0 {
			c.completeFile()
			return nil
		}

		if c.cancel != nil && c.stopping {
			return nil
		}

		if c.editIndex == 0 && strings.HasPrefix(strings.TrimSpace(value), "/") {
			command := strings.TrimSpace(value)
			if len(c.menu) > 0 {
				command = c.menu[c.selected].value
			}

			name, arg, _ := strings.Cut(command, " ")

			name = canonicalCommand(name)
			if c.operation == answering && c.cancel != nil {
				switch name {
				case "/q", "/exit":
					if arg != "" {
						c.add("Unexpected argument for " + name)
						return nil
					}

					if len(c.images) > 0 {
						c.add("Send the images first or press Esc to remove them")
						return nil
					}

					c.restoreDraft()

					c.quitAfterTurn = !c.quitAfterTurn
					if c.quitAfterTurn {
						c.add("Will quit after this response · /q again to cancel")
					} else {
						c.add("Quit cancelled")
					}

					return nil
				case "/effort":
					if arg != "" {
						if !slices.Contains(c.efforts(), arg) {
							c.add("! Unknown effort")
							return nil
						}

						if len(c.images) > 0 {
							c.add("Send the images first or press Esc to remove them")
							return nil
						}

						c.nextEffort = &arg
						c.restoreDraft()
						c.add("Next reasoning · " + arg)

						return nil
					}
				case "/rename":
					if strings.TrimSpace(arg) != "" {
						if len(c.images) > 0 {
							c.add("Send the images first or press Esc to remove them")
							return nil
						}

						title := strings.TrimSpace(c.expand(arg))
						c.nextTitle = &title
						c.restoreDraft()
						c.add("Will rename after this response")

						return nil
					}
				}
			}

			if name != "/paste" && name != "/queue" && name != "/steer" && name != "/clip" && name != "/copy" {
				if len(c.images) > 0 {
					c.add("Send the images first or press Esc to remove them")
					return nil
				}

				if c.cancel != nil && (c.operation != answering || !slices.Contains([]string{"/model", "/effort", "/rename", "/status", "/usage", "/help", "/bash", "/clear", "/mouse", "/search", "/prompts", "/statusline"}, name)) {
					c.add("Wait for the current response to finish before using " + name)
					return nil
				}
			}

			return c.execute(strings.TrimSpace(value))
		}

		if c.agent.Session().Alias == "" {
			c.add("Choose a model with Ctrl+P or /login first")
			return nil
		}

		if len(c.images) > 0 && strings.TrimSpace(value) == "" {
			value = imagePrompt
			expanded = value
		}

		display := value

		value = expanded
		if strings.TrimSpace(value) == "" || c.warnSecret(value, "enter") {
			return nil
		}

		if c.editIndex == 0 && c.cancel == nil {
			if err := c.agent.Session().SaveDraft(agent.Input{}); err != nil {
				c.add("! " + err.Error())
				return nil
			}
		}

		if c.editIndex != 0 {
			images := c.images
			if err := c.forkForEdit(); err != nil {
				c.add("! " + err.Error())
				return nil
			}

			c.images = images
		}

		if c.cancel != nil {
			c.pushSteering(value)

			return nil
		}

		c.setInput("")
		c.pastes = nil

		label := attachmentLine(len(c.images))

		cmd := c.send(value)
		c.afterDraftSent()

		if display != value {
			c.thread[len(c.thread)-1].text = label + strings.Map(terminal.Clean, display)
			c.reflow()
		}

		return cmd
	case "ctrl+j", "alt+enter":
		k = tea.KeyMsg{Type: tea.KeyEnter}
	}

	var cmd tea.Cmd

	c.editor, cmd = c.editor.Update(k)
	if value != c.editor.Value() {
		c.pos = len(c.history)
		c.suggest()
	}

	return cmd
}
