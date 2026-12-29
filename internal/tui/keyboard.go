// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/config"
)

const (
	keyboardPrefix             = settingsPrefix + "keyboard "
	keyShiftEnter  tea.KeyType = -1000
)

var keyNames = map[string]string{
	"enter": "Enter", "ctrl_enter": "Ctrl+Enter", "alt_enter": "Alt+Enter", "shift_enter": "Shift+Enter", "ctrl_j": "Ctrl+J", "ctrl_q": "Ctrl+Q",
}

var actionNames = map[string]string{
	config.SendOrSteer: "Send / Steer", config.SendOrQueue: "Send / Queue", config.Queue: "Queue", config.Newline: "New line", config.Disabled: "Disabled",
}

func composerBinding(k tea.KeyMsg) string {
	if k.Paste {
		return ""
	}

	if k.Alt {
		if k.Type == tea.KeyEnter {
			return "alt_enter"
		}

		return ""
	}

	switch k.Type {
	case tea.KeyEnter:
		return "enter"
	case tea.KeyF20:
		return "ctrl_enter"
	case tea.KeyF19:
		return "alt_enter"
	case keyShiftEnter:
		return "shift_enter"
	case tea.KeyCtrlJ:
		return "ctrl_j"
	case tea.KeyCtrlQ:
		return "ctrl_q"
	}

	return ""
}

// Only physical Enter can run a local command or confirm a slash command.
func (c *chat) messageShortcut(value, action string) tea.Cmd {
	if action == config.Disabled || c.pasting {
		return nil
	}

	expanded := c.expand(value)
	if c.operation.draftOnly() {
		if action == config.SendOrSteer && c.canSendDuringShell(value) && !strings.HasPrefix(expanded, "!") {
			return c.submit(value)
		}

		return c.showNotice("Draft kept · send after the operation finishes")
	}

	if strings.HasPrefix(strings.TrimPrefix(expanded, "/queue "), "!") {
		c.add("! Local Bash requires Enter and cannot be queued")
		return nil
	}

	slash := IsSlashCommand(strings.TrimSpace(value))
	if action == config.SendOrSteer || action == config.SendOrQueue && c.cancel == nil {
		if !slash || c.editIndex != 0 {
			return c.submit(value)
		}

		return nil
	}

	if c.cancel == nil || !c.validImages() || c.warnSecret(expanded, "queue") {
		return nil
	}

	if !slash {
		c.enqueue(value)
	} else if strings.HasPrefix(value, "/queue ") {
		c.enqueue(strings.TrimPrefix(value, "/queue "))
	}

	return nil
}

func (c *chat) shortcutLabel(fallback string, actions ...string) string {
	var keys []string

	for _, action := range actions {
		for _, key := range config.ComposerKeys {
			if c.cfg.KeyAction(key) == action {
				keys = append(keys, keyNames[key])
			}
		}
	}

	if len(keys) == 0 {
		return fallback
	}

	return strings.Join(keys, "/")
}

func (c *chat) queueShortcutHint() string {
	return c.shortcutLabel("/steer", config.SendOrSteer) + " Redirect this task · " + c.shortcutLabel("/queue", config.Queue, config.SendOrQueue) + " Queue next task"
}

func (c *chat) newlineHint() string {
	if keys := c.shortcutLabel("", config.Newline); keys != "" {
		return " · " + keys + " New line"
	}

	return ""
}

func (c *chat) sendHint() string {
	for _, key := range config.ComposerKeys {
		if action := c.cfg.KeyAction(key); action == config.SendOrSteer || action == config.SendOrQueue {
			return keyNames[key] + " Send"
		}
	}

	return ""
}

func (c *chat) shellHint() string {
	if keys := c.shortcutLabel("", config.SendOrSteer); keys != "" {
		return keys + " Send and background Bash · Esc Cancel Bash"
	}

	return "Draft only · Esc Cancel Bash"
}

func (c *chat) keyboardMenu(q string) {
	key, query, sub := strings.Cut(q, " ")
	prefix := keyboardPrefix

	var items []choice

	if sub {
		if !slices.Contains(config.ComposerKeys, key) {
			return
		}

		prefix += key + " "

		for _, action := range config.ComposerActions {
			label := actionNames[action]
			if c.cfg.KeyAction(key) == action {
				label = "✓ " + label
			}

			items = append(items, choice{action, label})
		}
	} else {
		query = q

		for _, key := range config.ComposerKeys {
			items = append(items, choice{key, fmt.Sprintf("%-16s %s", keyNames[key], actionNames[c.cfg.KeyAction(key)])})
		}

		items = append(items, choice{"test", "Test keyboard"}, choice{"reset", "Reset to defaults"})
	}

	for _, item := range filter(items, query) {
		if sub && query == "" && item.value == c.cfg.KeyAction(key) {
			c.selected = len(c.menu)
		}

		c.menu = append(c.menu, choice{prefix + item.value, item.detail})
	}
}

func (c *chat) keyboardBack(key string) {
	c.setInput(keyboardPrefix)

	for i, item := range c.menu {
		if item.value == keyboardPrefix+key {
			c.selected = i
			break
		}
	}
}

func (c *chat) keyboardSetting(value string) {
	key, action, sub := strings.Cut(value, " ")
	next := c.cfg

	next.UI.Keybindings = maps.Clone(c.cfg.UI.Keybindings)
	if next.UI.Keybindings == nil {
		next.UI.Keybindings = make(config.Keybindings)
	}

	switch key {
	case "test":
		c.keyboardBack(key)
		c.keyboardTest = "Press a key combination"

		return
	case "reset":
		var defaults config.File
		for _, k := range config.ComposerKeys {
			next.UI.Keybindings[k] = defaults.KeyAction(k)
		}
	default:
		if !sub {
			c.setInput(keyboardPrefix + key + " ")
			return
		}

		next.UI.Keybindings[key] = action
	}

	if err := next.ValidateKeybindings(); err != nil {
		c.panelNotice = err.Error()
		return
	}

	var err error
	if key == "reset" {
		err = c.cfg.SaveSetting("ui", "keybindings", next.UI.Keybindings)
	} else {
		err = c.cfg.SaveSetting("ui.keybindings", key, action)
	}

	if err != nil {
		c.panelNotice = "Not saved: " + singleLine(err.Error())
		return
	}

	c.cfg.UI.Keybindings = next.UI.Keybindings
	c.keyboardBack(key)
}

func (c *chat) testShortcut(k tea.KeyMsg) {
	if k.Paste {
		return
	}

	if k.Type == tea.KeyEsc {
		c.keyboardTest = ""
		return
	}

	if key := composerBinding(k); key != "" {
		c.keyboardTest = keyNames[key] + " · " + actionNames[c.cfg.KeyAction(key)]
	} else if k.Type == tea.KeyRunes {
		c.keyboardTest = "Text input · not a message shortcut"
	} else {
		c.keyboardTest = k.String() + " · not a message shortcut"
	}
}

func (c *chat) keyboardView() string {
	title := "Settings / Keyboard"
	query := strings.TrimPrefix(c.editor.Value(), keyboardPrefix)
	help := "Enter always confirms menus and commands."

	if key, q, sub := strings.Cut(query, " "); sub {
		title += " / " + keyNames[key]
		query = q

		if len(c.menu) > 0 {
			switch strings.TrimPrefix(c.menu[c.selected].value, keyboardPrefix+key+" ") {
			case config.SendOrSteer:
				help = "Send when idle. Redirect the current task while Toki answers."
			case config.SendOrQueue:
				help = "Send when idle. Queue a separate task while Toki answers."
			case config.Newline:
				help = "Insert a line break without sending the draft."
			case config.Queue:
				help = "Queue a separate task while Toki answers. Do nothing when idle."
			case config.Disabled:
				help = "Do nothing in message drafts."
			}
		}
	}

	if c.panelNotice != "" {
		help = c.panelNotice
	}

	return c.choicePanel(title, query, "↑↓ Select · Enter Choose · Esc Back", []string{help}, func(item choice) string { return item.detail })
}
