// Copyright 2026 Toki contributors
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/config"
)

func TestThemePicker(t *testing.T) {
	c := testChat(t)
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }
	before := c.View()
	c.setInput("/theme")
	press(tea.KeyEnter)
	press(tea.KeyDown)

	if !strings.Contains(c.View(), "48;2;29;32;33") || c.cfg.UI.Theme != "" {
		t.Fatal("missing Gruvbox preview or committed too early")
	}

	press(tea.KeyEsc)

	if c.View() != before {
		t.Fatal("Esc did not restore terminal colors")
	}

	data, err := os.ReadFile(c.cfg.Path)
	if err != nil || string(data) != "{}\n" {
		t.Fatal("preview modified config", err)
	}

	c.setInput("/theme gruvbox-dark-hard")
	press(tea.KeyEnter)

	cfg, err := (config.Paths{}).Inspect(c.cfg.Path)
	if err != nil || cfg.UI.Theme != "gruvbox-dark-hard" || c.cfg.UI.Theme != cfg.UI.Theme || !strings.Contains(c.View(), "48;2;29;32;33") {
		t.Fatal("theme did not persist", err)
	}

	c.cfg.NoColor = true
	if strings.Contains(c.View(), "\x1b") {
		t.Fatal("theme overrides --no-color")
	}
}

func TestThemeSaveFailure(t *testing.T) {
	c := testChat(t)
	c.cfg.Path = t.TempDir()
	c.setInput("/settings theme nord")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.cfg.UI.Theme != "" || !strings.Contains(c.View(), "not saved") || strings.Contains(c.View(), "48;2;") {
		t.Fatal(c.View())
	}
}
