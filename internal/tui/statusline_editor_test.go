// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/config"
)

func TestStatuslineEditorMovesAndSaves(t *testing.T) {
	c := testChat(t)

	c.cfg.UI.Statusline = config.Statusline{
		Left:  []config.Widget{config.WidgetModel, config.WidgetEffort, config.WidgetContext, config.WidgetUsage, config.WidgetCost},
		Right: []config.Widget{config.WidgetLimits},
	}

	const original = "ui:\n  mouse: false # keep this\n"
	if err := os.WriteFile(c.cfg.Path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	press := func(key tea.KeyMsg) { c.Update(key) }

	c.setInput("/statusline")
	press(tea.KeyMsg{Type: tea.KeyEnter})

	if len(c.menu) != len(config.StatuslineWidgets()) || c.menu[0] != (choice{"model", "Left · 1"}) || !strings.Contains(c.View(), "Space Left/Right/Hidden") {
		t.Fatal(c.View())
	}

	press(tea.KeyMsg{Type: tea.KeySpace}) // Model after limits.
	press(tea.KeyMsg{Type: tea.KeyLeft})
	press(tea.KeyMsg{Type: tea.KeyLeft}) // Stop at the start of the right side.

	if c.menu[c.selected] != (choice{"model", "Right · 1"}) {
		t.Fatal(c.View())
	}

	press(tea.KeyMsg{Type: tea.KeyRight})
	press(tea.KeyMsg{Type: tea.KeyRight}) // Stop at the end of the right side.

	if c.menu[c.selected] != (choice{"model", "Right · 2"}) {
		t.Fatal(c.View())
	}

	press(tea.KeyMsg{Type: tea.KeySpace}) // Hide model.
	press(tea.KeyMsg{Type: tea.KeyRight}) // Hidden widgets cannot be reordered.

	if c.menu[c.selected] != (choice{"model", "Hidden"}) {
		t.Fatal(c.View())
	}

	press(tea.KeyMsg{Type: tea.KeySpace}) // Restore it at the end of the left side.
	press(tea.KeyMsg{Type: tea.KeyDown})
	press(tea.KeyMsg{Type: tea.KeySpace}) // Hide limits.

	if c.cfg.UI.Statusline.Has(config.WidgetGit) || !c.cfg.UI.Statusline.Has(config.WidgetLimits) {
		t.Fatal("edits applied before saving")
	}

	press(tea.KeyMsg{Type: tea.KeyDown})  // Select the hidden Git widget.
	press(tea.KeyMsg{Type: tea.KeySpace}) // Hidden → Left.
	press(tea.KeyMsg{Type: tea.KeySpace}) // Left → Right.
	press(tea.KeyMsg{Type: tea.KeyEnter})

	cfg, err := (config.Paths{}).Inspect(c.cfg.Path)
	if err != nil {
		t.Fatal(err)
	}

	wantLeft := []config.Widget{config.WidgetEffort, config.WidgetContext, config.WidgetUsage, config.WidgetCost, config.WidgetModel}
	wantRight := []config.Widget{config.WidgetGit}

	for _, s := range []config.Statusline{cfg.UI.Statusline, c.cfg.UI.Statusline} {
		if !slices.Equal(s.Left, wantLeft) || !slices.Equal(s.Right, wantRight) {
			t.Fatalf("wrong layout: %+v", s)
		}
	}

	data, err := os.ReadFile(c.cfg.Path)
	if err != nil || !strings.Contains(string(data), "mouse: false # keep this") || c.statuslineEdit != nil || c.editor.Value() != "" {
		t.Fatal(err, string(data), c.View())
	}
}

func TestStatuslineEditorCancelAndFailedSave(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Statusline.Left = []config.Widget{config.WidgetModel, config.WidgetCost}

	const invalid = "ui: ["
	if err := os.WriteFile(c.cfg.Path, []byte(invalid), 0o600); err != nil {
		t.Fatal(err)
	}

	c.setInput("draft text")
	c.images = []string{"draft image"}
	c.stashDraft()
	c.setInput("/statusline")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	c.key(tea.KeyMsg{Type: tea.KeyRight})
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.statuslineEdit == nil || c.statuslineEdit.Left[0] != config.WidgetCost || c.cfg.UI.Statusline.Left[0] != config.WidgetModel || !strings.Contains(c.View(), "not saved") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	data, err := os.ReadFile(c.cfg.Path)
	if err != nil || string(data) != invalid || c.statuslineEdit != nil || c.editor.Value() != "draft text" || !slices.Equal(c.images, []string{"draft image"}) {
		t.Fatal(err, string(data), c.View())
	}
}

func TestStatuslineEditorSavesEmptySidesInJSON(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Statusline = config.Statusline{Left: []config.Widget{config.WidgetModel}, Right: []config.Widget{config.WidgetLimits}}
	c.setInput("/statusline")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	c.key(tea.KeyMsg{Type: tea.KeySpace})
	c.key(tea.KeyMsg{Type: tea.KeySpace})
	c.key(tea.KeyMsg{Type: tea.KeyUp})
	c.key(tea.KeyMsg{Type: tea.KeySpace})
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	data, err := os.ReadFile(c.cfg.Path)
	if err != nil || !json.Valid(data) || !strings.Contains(string(data), `"left": []`) || !strings.Contains(string(data), `"right": []`) || c.statusRows() != 0 {
		t.Fatal(err, string(data), c.View())
	}
}

func TestStatuslineEditorPreviewsDisplayOrder(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Statusline = config.Statusline{
		Left:  []config.Widget{config.WidgetModel, config.WidgetGit},
		Right: []config.Widget{},
	}
	c.git = gitStatus{branch: "topic", worktree: "my tree"}
	original := c.status()

	c.setInput("/statusline")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	c.key(tea.KeyMsg{Type: tea.KeyRight})

	if got := c.status(); got != " topic (my tree) · model-primary" {
		t.Fatal(got)
	}

	c.key(tea.KeyMsg{Type: tea.KeyUp}) // Select Git.
	c.key(tea.KeyMsg{Type: tea.KeySpace})

	want := []choice{{"model", "Left · 1"}, {"git", "Right · 1"}}
	if !slices.Equal(c.menu[:len(want)], want) || c.menu[len(want)].detail != "Hidden" {
		t.Fatal(c.menu)
	}

	if got := c.status(); !strings.HasPrefix(got, "model-primary ") || !strings.HasSuffix(got, " topic (my tree)") {
		t.Fatal(got)
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if got := c.status(); got != original {
		t.Fatal(got)
	}
}
