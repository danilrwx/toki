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
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
)

type overlay uint8

const (
	noOverlay overlay = iota
	diagOverlay
	asideOverlay
	appearanceOverlay
	galleryOverlay
	browserOverlay
	statsOverlay
	statuslineOverlay
	queueOverlay
	taskOverlay
	routeOverlay
)

// Rendering and input must agree on which screen owns the next event.
func (c *chat) activeOverlay() overlay {
	switch {
	case c.routes != nil:
		return routeOverlay
	case c.taskPanel != nil:
		return taskOverlay
	case c.diagOpen:
		return diagOverlay
	case c.btw.expanded:
		return asideOverlay
	case c.look != nil && c.statuslineEdit == nil:
		return appearanceOverlay
	case c.gallery.preview != "":
		return galleryOverlay
	case c.browser != nil:
		return browserOverlay
	case c.statsPanel != nil:
		return statsOverlay
	case c.statuslineEdit != nil:
		return statuslineOverlay
	case c.queuePicker != nil:
		return queueOverlay
	default:
		return noOverlay
	}
}

func (c *chat) key(k tea.KeyMsg) tea.Cmd {
	if k.Type != tea.KeyCtrlR || !c.modelMenu() {
		c.confirmRecapModel = ""
	}

	c.toast = nil
	c.panelNotice = ""
	previousEscape := c.lastEscape
	c.lastEscape = time.Time{}

	if c.keyboardTest != "" {
		c.testShortcut(k)
		return nil
	}

	if k.Type == tea.KeyCtrlZ && !k.Paste {
		return tea.Suspend
	}

	if c.taskPanel != nil && !k.Paste && k.Type == tea.KeyEsc {
		c.backWork()
		return nil
	}

	if c.ibis != nil {
		switch k.String() {
		case "pgup", "pgdown", "alt+pgup", "alt+pgdown", "ctrl+home", "ctrl+end":
			return c.composerKey(k, previousEscape)
		default:
			return c.ibisKey(k)
		}
	}

	screen := c.activeOverlay()
	if !k.Paste && k.Alt && (k.Type == tea.KeyLeft || k.Type == tea.KeyRight) {
		inAgentChat := screen == taskOverlay && c.taskPanel.agents && c.taskPanel.detail
		inMainChat := screen == noOverlay && c.picker == "" && c.editor.Value() == "" && len(c.images) == 0 && c.editIndex == 0

		if inAgentChat || inMainChat {
			if k.Type == tea.KeyLeft {
				return c.cycleAgent(-1)
			}

			return c.cycleAgent(1)
		}
	}

	if screen == appearanceOverlay {
		return c.appearanceKey(k)
	}

	if screen == browserOverlay {
		return c.browserKey(k)
	}

	// Translate list shortcuts before any modal handler consumes the key.
	if !k.Paste && !k.Alt && (k.Type == tea.KeyCtrlP || k.Type == tea.KeyCtrlN) {
		if screen == noOverlay && len(c.menu) == 0 {
			value := c.editor.Value()
			if c.picker != "" || c.mention != "" || c.modelMenu() || c.settingsPanel() || c.skillsPanel() || c.editIndex == 0 && IsSlashCommand(value) && !strings.Contains(value, " ") {
				return nil
			}
		} else if k.Type == tea.KeyCtrlP {
			k.Type = tea.KeyUp
		} else {
			k.Type = tea.KeyDown
		}
	}

	switch screen {
	case routeOverlay:
		if !k.Paste {
			c.routeKey(k.String())
		}

		return nil
	case taskOverlay:
		if !k.Paste {
			c.taskKey(k.String())
		}

		return nil
	case asideOverlay:
		c.btw.key(k, c.height)
		return nil
	case diagOverlay:
		c.diagKey(k)
		return nil
	case noOverlay:
		if !k.Paste && !k.Alt && k.Type == tea.KeyDown && c.ibisShortcut() {
			return c.openIbis()
		}

		if !k.Paste && k.Type == tea.KeyF12 && c.diag != nil {
			c.diagOpen, c.diagOffset = true, 0
			return nil
		}

		if !k.Paste && k.Type == tea.KeyF4 && len(c.btw.entries) > 0 {
			c.btw.expanded, c.btw.hidden = true, false
			return nil
		}
	case galleryOverlay:
		switch k.String() {
		case " ", "esc", "ctrl+c":
			c.gallery.preview = ""
		case "up":
			c.gallery.offset = max(0, c.gallery.offset-1)
		case "down":
			c.gallery.offset++
		}

		return nil
	case statsOverlay:
		if !k.Paste {
			return c.statsKey(k)
		}

		return nil
	}

	if c.operation.draftOnly() && !k.Paste && (k.Type == tea.KeyEsc || k.Type == tea.KeyCtrlC) {
		c.stopping = true
		c.cancel()

		return nil
	}

	switch screen {
	case statuslineOverlay:
		if !k.Paste {
			return c.statuslineKey(k.String())
		}

		return nil
	case queueOverlay:
		if k.Paste || c.queuePickerKey(k.String()) {
			return nil
		}
	}

	return c.composerKey(k, previousEscape)
}

func (c *chat) composerKey(k tea.KeyMsg, previousEscape time.Time) tea.Cmd {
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

	value := c.editor.Value()
	if c.picker == "" && len(c.menu) == 0 && c.mention == "" && !IsSlashCommand(value) {
		k = c.profileKey(k)
		if k.String() == "shift+tab" && c.cfg.UI.KeymapName() == "pi" {
			return c.cycleDraftEffort()
		}
		// Handle queueing before clearing a possible repeat-to-confirm warning.
		if k.Type == tea.KeyTab && !k.Alt && c.operation == answering && c.cfg.UI.KeymapName() == "codex" {
			text := strings.TrimSpace(value)
			if !strings.HasPrefix(value, "!") && !IsSlashCommand(text) && (text != "" || len(c.images) > 0) {
				return c.messageShortcut(value, config.Queue)
			}
		}
	}

	key := k.String()
	binding := composerBinding(k)

	action := c.cfg.KeyAction(binding)
	if binding != "enter" && (action == "" || action == config.Newline || action == config.Disabled) {
		c.confirmation = [32]byte{}
	}

	if c.kind == "skills" && key == "ctrl+t" && len(c.menu) > 0 {
		if c.cancel == nil {
			c.toggleSkill()
		}

		return nil
	}

	if c.kind == "skills" && key == "enter" && (len(c.menu) == 0 || c.cancel != nil || c.selectedSkill().Disabled) {
		return nil
	}

	if c.modelPanel() && len(c.menu) > 0 && key == "ctrl+a" && c.cancel == nil {
		draft := c.cfg.Agents
		if draft.Parallel == 0 {
			draft = agent.DefaultDelegation()
		}

		c.routes = &routeEditor{alias: strings.TrimPrefix(c.menu[c.selected].value, "/model "), draft: draft}

		return nil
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

	if (key == " " || key == "tab" || key == "shift+tab") && !k.Paste && c.themes != nil && len(c.menu) > 0 {
		switch key {
		case "shift+tab":
			c.themeInputBackground = !c.themeInputBackground
		case "tab":
			c.themePromptBackground = !c.themePromptBackground
		default:
			c.themeBackground = !c.themeBackground
		}

		return nil
	}

	if key == "esc" && (c.modelMenu() || c.skillsPanel() || c.themes != nil) {
		c.restoreDraft()
		return nil
	}

	if key == "esc" && len(c.images) > 0 {
		c.images[len(c.images)-1] = ""
		c.images = c.images[:len(c.images)-1]

		return nil
	}

	if c.aside != nil && !c.aside.stopping && (key == "esc" || key == "ctrl+c") {
		c.aside.stopping = true
		c.aside.cancel()

		return nil
	}

	if c.cancel != nil && (key == "esc" || key == "ctrl+c") {
		c.stopping = true
		c.cancel()

		return nil
	}

	if key == " " && c.settingsPanel() && value == settingsPrefix && len(c.menu) > 0 {
		switch strings.TrimPrefix(c.menu[c.selected].value, settingsPrefix) {
		case "background_on_steer", "resume", "welcome", "updates", "quota", "mouse", "bash", "code_background", "prompt_background", "input_background", "transparent_background":
			return c.execute(value)
		}
	}

	switch key {
	case "ctrl+r":
		if c.modelMenu() {
			if len(c.menu) > 0 {
				return c.markRecapModel()
			}

			return nil
		}

		if strings.HasPrefix(value, "/resume ") {
			return nil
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
	case "esc", "ctrl+c":
		if name, _, ok := strings.Cut(strings.TrimPrefix(value, settingsPrefix), " "); ok && strings.HasPrefix(value, settingsPrefix) && key == "esc" && c.editIndex == 0 {
			if option, _, sub := strings.Cut(strings.TrimPrefix(value, keyboardPrefix), " "); name == "keyboard" && sub {
				c.keyboardBack(option)
			} else {
				c.settingsBack(name)
			}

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

		if value == "" && (c.queueDraft != nil || len(c.recovered) > 0) {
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
		return c.cycleTools()
	case "ctrl+b":
		if !k.Paste {
			if c.cancel != nil {
				if id := c.agent.DetachChild(); id != 0 {
					return c.showNotice(fmt.Sprintf("Background agent a%d · /agents", id))
				}
			}

			if c.tasks == nil && c.cfg.Agents.Enabled && c.agent.Children() != nil && len(c.agent.Children().List()) > 0 {
				return c.openWork(true)
			}
		}

		if c.tasks != nil && !k.Paste {
			if id := c.tasks.Detach(); id != 0 {
				return c.showNotice(fmt.Sprintf("Background job %d · /jobs", id))
			}

			return c.openWork(false)
		}
	case "ctrl+d":
		if c.modelMenu() && len(c.menu) > 0 {
			c.markDefaultModel()
			return nil
		}

		if c.cancel == nil && c.editIndex == 0 && !IsSlashCommand(value) {
			expanded := c.expand(value)
			if agent.PossibleSecret(expanded) || strings.HasPrefix(expanded, "!") || IsSlashCommand(expanded) || c.agent.Session().Alias == "" && (value != "" || len(c.images) > 0) {
				c.add("! This draft cannot be saved · clear it first")
				return nil
			}

			return tea.Quit
		}
	case "ctrl+p":
		return c.openModelPicker()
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
		if !c.pasting && !c.stopping && c.picker == "" && c.editIndex == 0 && !c.modelMenu() && !c.settingsPanel() && !c.skillsPanel() {
			c.queuePicker = &queuePicker{}
			c.refreshQueuePicker()

			switch len(c.queuePicker.items) {
			case 0:
				c.queuePicker = nil
			case 1:
				c.queuePickerKey("enter")
			}
		}

		return nil
	case "tab":
		if (c.modelMenu() || c.kind == "skills") && len(c.menu) > 0 {
			c.setInput(c.menu[c.selected].value)
			return nil
		}

		if value == "" && c.cancel == nil && c.editIndex == 0 && len(c.images) == 0 {
			c.pick("edit")
			return nil
		}

		if c.mention != "" && len(c.menu) > 0 {
			c.completeFile()
			return nil
		}

		if strings.HasPrefix(value, "!") {
			c.completeShellPath(value)
			return nil
		}

		if strings.HasPrefix(value, settingsPrefix) {
			if len(c.menu) > 0 {
				c.setInput(c.menu[c.selected].value)
			}

			return nil
		}

		if len(c.menu) > 0 {
			c.setInput(c.menu[c.selected].value + " ")
		}

		return nil
	}

	if binding != "" {
		// Enter always confirms menus and explicit commands. Other bindings
		// must never turn a draft into an executable local command.
		if binding == "enter" && !c.operation.draftOnly() && (c.mention != "" || IsSlashCommand(strings.TrimSpace(value)) || strings.HasPrefix(c.expand(value), "!")) {
			return c.submit(value)
		}

		if action != config.Newline {
			return c.messageShortcut(value, action)
		}

		c.confirmation = [32]byte{}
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

func (c *chat) openModelPicker() tea.Cmd {
	if c.pasting || c.editIndex != 0 || c.cancel != nil && c.operation != answering {
		return nil
	}

	if !IsSlashCommand(c.editor.Value()) {
		c.stashDraft()
	}

	return c.executePicker("/model")
}

func (c *chat) cycleTools() tea.Cmd {
	c.toggleBash()

	label := "Tool calls · grouped"
	if c.toolDetails {
		label = "Tool calls · detailed"
	} else if c.expanded {
		label = "Tool calls · brief"
	}

	return c.showNotice(label)
}
