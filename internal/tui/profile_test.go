// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/config"
)

func TestProfilePreviewAndApply(t *testing.T) {
	c := testChat(t)
	c.Update(tea.WindowSizeMsg{Width: 116, Height: 30})

	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }

	c.setInput("draft")
	c.images = []string{"fixture"}
	c.stashDraft()
	c.setInput("/profile")
	press(tea.KeyEnter)
	press(tea.KeyRight)

	if c.look == nil || c.cfg.UI.ProfileName() != "toki" || !strings.Contains(ansi.Strip(c.View()), "Ctrl+L models") {
		t.Fatal(c.View())
	}

	press(tea.KeyEsc)

	data, err := os.ReadFile(c.cfg.Path)
	if err != nil || string(data) != "{}\n" || c.look != nil || c.editor.Value() != "draft" || len(c.images) != 1 {
		t.Fatal(err, string(data), c.View())
	}

	c.stashDraft()
	c.setInput("/settings profile")
	press(tea.KeyEnter)
	press(tea.KeyRight)
	press(tea.KeyDown)
	press(tea.KeyDown)
	press(tea.KeyLeft)
	press(tea.KeyEnter)

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || c.look != nil || saved.UI.ProfileName() != "pi" || saved.UI.AppearanceName() != "pi" || saved.UI.KeymapName() != "claude" || c.cfg.KeyAction("enter") != config.SendOrQueue || !c.appearance.HideStats || c.editor.Value() != "draft" || len(c.images) != 1 {
		t.Fatal(err, c.View())
	}
}

func TestProfileCommands(t *testing.T) {
	c := testChat(t)
	a := c.agent
	run := func(command string) { c.setInput(command); c.key(tea.KeyMsg{Type: tea.KeyEnter}) }
	run("/appearance codex")
	run("/keymap pi")
	run("/profile claude")

	if c.cfg.UI.AppearanceName() != "codex" || !c.cfg.UI.InputBackground || c.cfg.UI.KeymapName() != "pi" || c.expanded {
		t.Fatal(c.View())
	}

	run("/help")

	if !strings.Contains(c.content, "Ctrl+L models") || strings.Contains(c.content, "Ctrl+P models") || strings.Contains(c.content, "scrollback · Ctrl+L") {
		t.Fatal(c.content)
	}

	run("/appearance default")
	run("/keymap default")

	if c.cfg.UI.KeymapName() != "claude" || !c.expanded || !c.toolDetails || c.cfg.UI.InputBackground || c.agent != a || a.Stats().Total.Requests != 0 {
		t.Fatal(c.View())
	}

	run("/profile toki")

	if c.expanded || c.toolDetails || c.cfg.UI.Appearance.Input.Marker != "" || c.cfg.KeyAction("enter") != config.SendOrSteer {
		t.Fatal(c.View())
	}
}

func TestProfileSaveFailure(t *testing.T) {
	c := testChat(t)
	c.cfg.Path = ""
	c.profileCommand("/keymap", "")
	c.key(tea.KeyMsg{Type: tea.KeyLeft})
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.look == nil || c.look.problem == "" || c.cfg.UI.KeymapName() != "toki" {
		t.Fatal(c.View())
	}
}

func TestProfileStatuslineReset(t *testing.T) {
	c := testChat(t)
	if err := os.WriteFile(c.cfg.Path, []byte("ui: {profile: pi, statusline: {left: [], right: []}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil {
		t.Fatal(err)
	}

	c.cfg = cfg
	c.openStatuslineEditor()
	c.statuslineKey("r")

	if !c.displayStatusline().Has(config.WidgetUsage) {
		t.Fatal("wrong default layout")
	}

	c.statuslineKey("enter")
	c.profileCommand("/profile", "codex")

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !saved.UI.Statusline.Has(config.WidgetContext) || saved.UI.Statusline.Has(config.WidgetUsage) || saved.UI.Statusline.Left != nil || saved.UI.Statusline.Right != nil {
		t.Fatal(err, saved.UI.Statusline)
	}
}

func TestProfileThemeDoesNotPinBackgrounds(t *testing.T) {
	c := testChat(t)
	c.profileCommand("/profile", "pi")
	c.chooseTheme("nord")
	c.profileCommand("/profile", "codex")

	cfg, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || cfg.UI.Theme != "nord" || !cfg.UI.InputBackground || !c.cfg.UI.InputBackground {
		t.Fatal(err, cfg.UI)
	}
}

func TestPiDraftShortcuts(t *testing.T) {
	c := testChat(t)
	c.profileCommand("/keymap", "pi")
	c.setInput("keep draft")

	var copied string

	c.copyText = func(value string) error { copied = value; return nil }
	c.lastAnswer = "last answer"

	cmd := c.key(tea.KeyMsg{Type: tea.KeyCtrlX})
	if cmd == nil {
		t.Fatal("no copy command")
	}

	cmd()
	c.key(tea.KeyMsg{Type: tea.KeyShiftTab})

	if copied != c.lastAnswer || c.currentEffort() != "low" || c.editor.Value() != "keep draft" {
		t.Fatal(copied, c.currentEffort(), c.editor.Value())
	}

	c.cancel = func() {}
	c.operation = answering
	c.key(tea.KeyMsg{Type: tea.KeyShiftTab})

	if c.nextEffort == nil || *c.nextEffort != "medium" || c.currentEffort() != "low" {
		t.Fatal("changed effort during reply")
	}
}

func TestProfileModelWidget(t *testing.T) {
	for _, name := range config.ProfileNames {
		c := testChat(t)
		c.cfg = c.cfg.WithProfile(name, "", "")
		c.applyAppearance()
		c.setInput("draft")

		x := strings.Index(ansi.Strip(c.status()), "model-primary")
		if x < 0 {
			t.Fatal(name, c.status())
		}

		c.clickWidget(x)

		if !c.modelMenu() {
			t.Fatal(name, "model click did not open picker")
		}

		c.key(tea.KeyMsg{Type: tea.KeyEsc})

		if c.editor.Value() != "draft" {
			t.Fatal(name, "lost draft")
		}
	}
}
