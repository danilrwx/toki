// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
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
