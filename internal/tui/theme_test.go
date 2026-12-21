// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestThemePreview(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.CodeBackground = true
	c.cfg.Paths.Themes = t.TempDir()
	key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }

	c.setInput("/theme")
	key(tea.KeyEnter)

	if c.themes == nil || c.menu[c.selected].value != "/theme ansi" {
		t.Fatal("expected active theme")
	}

	key(tea.KeyDown)

	if c.displayPalette() == nil || c.cfg.Palette != nil || c.codeBackground == nil || !strings.Contains(c.View(), "48;2;") {
		t.Fatal("missing live preview")
	}

	key(tea.KeyEsc)

	if c.displayPalette() != nil || c.codeBackground != nil || c.editor.Value() != "" {
		t.Fatal("preview not canceled")
	}

	data, err := os.ReadFile(c.cfg.Path)
	if err != nil || string(data) != "{}\n" {
		t.Fatal("preview wrote settings")
	}

	var custom strings.Builder
	for i := 0; i < 16; i++ {
		fmt.Fprintf(&custom, "base%02X: '%06x'\n", i, i)
	}

	if err := os.WriteFile(filepath.Join(c.cfg.Paths.Themes, "custom.yaml"), []byte(custom.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	c.setInput("/theme cust")

	if len(c.menu) != 1 || c.displayPalette() == nil {
		t.Fatal("custom theme missing")
	}

	key(tea.KeyEnter)

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.UI.Theme != "custom" || c.cfg.Palette == nil || c.themes != nil {
		t.Fatal("theme not saved", err)
	}

	c.setInput("/theme ansi")
	key(tea.KeyEnter)

	if c.cfg.Palette != nil || c.codeBackground != nil || c.cfg.UI.Theme != "ansi" {
		t.Fatal("cannot restore terminal colors")
	}
}

func TestThemeBackgroundToggle(t *testing.T) {
	c := testChat(t)
	c.cfg.Paths.Themes = t.TempDir()
	key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }

	c.setInput("/theme nord")
	key(tea.KeySpace)

	if c.codeBackground == nil || c.cfg.UI.CodeBackground {
		t.Fatal("expected temporary background")
	}

	key(tea.KeyEsc)

	if c.codeBackground != nil || c.cfg.UI.CodeBackground {
		t.Fatal("cancel kept background")
	}

	c.setInput("/theme nord")
	key(tea.KeySpace)
	key(tea.KeyEnter)

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !saved.UI.CodeBackground || saved.UI.Theme != "nord" || c.codeBackground == nil {
		t.Fatal("theme and background not saved", err)
	}

	c.setInput("/settings code_background")
	key(tea.KeyEnter)

	saved, err = c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.UI.CodeBackground || saved.UI.Theme != "nord" || c.codeBackground != nil {
		t.Fatal("settings toggle failed", err)
	}
}
