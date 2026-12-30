// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
)

func TestKeyboardMenu(t *testing.T) {
	c := testChat(t)
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }

	c.setInput("/settings keyboard")
	press(tea.KeyEnter)

	if c.editor.Value() != keyboardPrefix || !strings.Contains(c.View(), "Ctrl+Enter") {
		t.Fatal(c.View())
	}

	press(tea.KeyEnter)
	press(tea.KeyDown)
	press(tea.KeyDown)
	press(tea.KeyEnter)

	if c.cfg.KeyAction("enter") != config.Newline || c.editor.Value() != keyboardPrefix {
		t.Fatal(c.View())
	}

	press(tea.KeyDown)
	press(tea.KeyEnter)

	if c.menu[c.selected].value != keyboardPrefix+"ctrl_enter send_or_queue" {
		t.Fatal(c.View())
	}

	press(tea.KeyDown)
	press(tea.KeyEnter)

	if !strings.Contains(c.panelNotice, "at least one") || c.cfg.KeyAction("ctrl_enter") != config.SendOrQueue {
		t.Fatal(c.View())
	}

	press(tea.KeyEsc)

	if c.editor.Value() != keyboardPrefix || c.selected != 1 {
		t.Fatal(c.View())
	}

	c.setInput(keyboardPrefix + "test")
	press(tea.KeyEnter)
	press(tea.KeyEnter)

	if !strings.Contains(ansi.Strip(c.View()), "Enter · New line") {
		t.Fatal(c.View())
	}

	c.Update(sequence("?CSI[49 51 59 53 117]?"))
	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("private paste"), Paste: true})

	if !strings.Contains(ansi.Strip(c.View()), "Ctrl+Enter · Send / Queue") || c.editor.Value() != keyboardPrefix || c.cancel != nil {
		t.Fatal(c.View())
	}

	press(tea.KeyEsc)
	c.setInput(keyboardPrefix + "reset")
	press(tea.KeyEnter)

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.KeyAction("enter") != config.SendOrSteer || c.cfg.KeyAction("enter") != config.SendOrSteer {
		t.Fatal(err, c.View())
	}
}

func TestCustomMessageShortcuts(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Keybindings = config.Keybindings{"enter": config.Newline, "ctrl_enter": config.SendOrSteer, "alt_enter": config.SendOrQueue, "ctrl_q": config.Disabled, "ctrl_j": config.Queue}
	c.setInput("draft")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.editor.Value() != "draft\n" || !strings.Contains(c.editorHint(), "Ctrl+Enter Send") {
		t.Fatal(c.View())
	}

	c.Update(sequence("?CSI[50 55 59 53 59 49 51 126]?"))

	if c.cancel == nil {
		t.Fatal("Ctrl+Enter did not send")
	}
	defer c.finish()

	c.setInput("correction")

	c.images = []string{"fixture"}
	if hint := c.editorHint(); !strings.Contains(hint, "Ctrl+Enter Redirect") || !strings.Contains(hint, "Ctrl+J/Alt+Enter Queue") {
		t.Fatal(hint)
	}

	c.Update(sequence("?CSI[49 51 59 53 117]?"))
	c.setInput("next")
	c.key(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})

	if c.steer.Len() != 1 || len(c.queue) != 1 || c.queue[0].Text != "next" || len(c.steer.snapshot()[0].Images) != 1 {
		t.Fatal("wrong destination for draft")
	}
}

func TestNewlineWhileDraftOnly(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Keybindings = config.Keybindings{"ctrl_enter": config.Newline}

	_ = c.begin(compacting, func(context.Context) tea.Msg { return nil })
	defer c.finish()

	for _, key := range []sequence{"?CSI[49 51 59 50 117]?", "?CSI[50 55 59 50 59 49 51 126]?", "?CSI[49 51 59 53 117]?", "?CSI[50 55 59 51 59 49 51 126]?"} {
		c.setInput("draft")
		c.Update(key)

		if c.editor.Value() != "draft\n" || c.operation != compacting {
			t.Fatalf("%s: %q", key, c.editor.Value())
		}
	}
}

func TestMessageBindingsNeverRunCommands(t *testing.T) {
	c := testChat(t)

	c.cfg.UI.Keybindings = config.Keybindings{"ctrl_j": config.SendOrSteer, "shift_enter": config.SendOrQueue}
	for _, text := range []string{"!echo local", "!!echo private", "/exit"} {
		c.setInput(text)

		for _, key := range []tea.KeyType{tea.KeyCtrlJ, keyShiftEnter} {
			if c.key(tea.KeyMsg{Type: key}) != nil || c.cancel != nil || c.editor.Value() != text {
				t.Fatal("shortcut executed command")
			}
		}
	}
}

func TestKeyboardProfileDispatch(t *testing.T) {
	for _, tc := range []struct {
		name                string
		model               tea.KeyMsg
		tools, queue, steer tea.KeyType
		hint                string
	}{
		{"toki", tea.KeyMsg{Type: tea.KeyCtrlP}, tea.KeyCtrlO, tea.KeyCtrlQ, tea.KeyEnter, "Ctrl+Q"},
		{"pi", tea.KeyMsg{Type: tea.KeyCtrlL}, tea.KeyCtrlO, tea.KeyF19, tea.KeyEnter, "Alt+Enter"},
		{"codex", tea.KeyMsg{Type: tea.KeyRunes, Alt: true, Runes: []rune{'m'}}, tea.KeyCtrlT, tea.KeyTab, tea.KeyEnter, "Tab"},
		{"claude", tea.KeyMsg{Type: tea.KeyRunes, Alt: true, Runes: []rune{'m'}}, tea.KeyCtrlO, tea.KeyEnter, tea.KeyF20, "Enter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testChat(t)
			c.cfg.UI.Keymap = tc.name
			press := func(key tea.KeyType) { c.key(tea.KeyMsg{Type: key}) }

			c.setInput("draft")
			c.key(tc.model)

			if !c.modelMenu() || !strings.Contains(strings.ToLower(c.keymapHelp()), tc.model.String()) {
				t.Fatal(c.keymapHelp(), c.editor.Value())
			}

			prev := c.selected

			press(tea.KeyCtrlP)

			if prev == c.selected {
				t.Fatal("Ctrl+P didn't navigate model picker")
			}

			press(tea.KeyEsc)

			if c.editor.Value() != "draft" {
				t.Fatal("lost draft")
			}

			press(tc.tools)

			if c.toast == nil || !strings.Contains(c.toast.text, "Tool calls") || !strings.Contains(strings.ToLower(c.keymapHelp()), tc.tools.String()) {
				t.Fatal(c.keymapHelp())
			}

			press(tea.KeyEnter)

			if c.cancel == nil {
				t.Fatal("Enter didn't submit while idle")
			}
			defer c.finish()

			c.setInput("later")

			if !strings.Contains(c.queueShortcutHint(), tc.hint) {
				t.Fatal(c.queueShortcutHint())
			}

			press(tc.queue)
			c.setInput("now")
			press(tc.steer)

			if len(c.queue) != 1 || c.queue[0].Text != "later" || c.steer.Len() != 1 || c.steer.snapshot()[0].Text != "now" {
				t.Fatal("wrong queue/steer destinations")
			}
		})
	}
}

func TestKeyboardHistoryProfiles(t *testing.T) {
	for _, name := range []string{"codex", "claude"} {
		c := testChat(t)
		c.cfg.UI.Keymap = name
		c.historyLoaded = true
		c.history = []agent.Input{{Text: "prior"}}
		c.pos = len(c.history)
		c.key(tea.KeyMsg{Type: tea.KeyCtrlP})

		if c.editor.Value() != "prior" {
			t.Fatal(name, c.editor.Value())
		}

		c.key(tea.KeyMsg{Type: tea.KeyCtrlN})

		if c.editor.Value() != "" {
			t.Fatal(name, c.editor.Value())
		}
	}
}

func TestKeyboardCodexTabCompletion(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Keymap = "codex"

	_ = c.send("start")
	defer c.finish()

	c.setInput("/mod")
	c.key(tea.KeyMsg{Type: tea.KeyTab})

	if c.editor.Value() != "/model " || len(c.queue) != 0 {
		t.Fatal(c.editor.Value())
	}
}

func TestKeyboardCodexTabConfirm(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Keymap = "codex"

	_ = c.send("start")
	defer c.finish()

	c.setInput("-----BEGIN OPENSSH PRIVATE KEY-----")

	tab := tea.KeyMsg{Type: tea.KeyTab}
	c.key(tab)

	if len(c.queue) != 0 || !strings.Contains(c.content, "Possible secret") {
		t.Fatal("missing warning")
	}

	c.key(tab)

	if len(c.queue) != 1 {
		t.Fatal("Tab did not confirm")
	}
}
