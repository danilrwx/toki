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
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/config"
)

func TestStatuslineEditorMovesAndSaves(t *testing.T) {
	c := testChat(t)

	const original = "ui:\n  mouse: false # keep this\n"
	if err := os.WriteFile(c.cfg.Path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }

	c.setInput("/statusline")
	press(tea.KeyEnter)

	screen := ansi.Strip(c.View())
	if !strings.Contains(screen, "Space Toggle") || !strings.Contains(screen, "Disabled") || !strings.Contains(strings.Split(screen, "\n")[1], "Right") {
		t.Fatal(screen)
	}

	press(tea.KeyDown)

	screen = ansi.Strip(c.View())

	press(tea.KeySpace)

	if got := ansi.Strip(c.View()); !strings.Contains(got, "❯ [ ] Reasoning") || strings.Contains(c.status(), "default") {
		t.Fatal(got)
	}

	press(tea.KeySpace)

	if got := ansi.Strip(c.View()); got != screen {
		t.Fatal(got)
	}

	press(tea.KeyShiftUp)
	press(tea.KeyTab)
	press(tea.KeySpace) // Disable context.
	press(tea.KeyTab)
	press(tea.KeyRight) // Enable usage on the right.
	press(tea.KeyShiftUp)

	if c.cfg.UI.Statusline.Has(config.WidgetUsage) || !c.cfg.UI.Statusline.Has(config.WidgetContext) {
		t.Fatal("edits applied before saving")
	}

	press(tea.KeyEnter)

	cfg, err := (config.Paths{}).Inspect(c.cfg.Path)
	if err != nil {
		t.Fatal(err)
	}

	wantLeft := []config.Widget{config.WidgetEffort, config.WidgetModel, config.WidgetGit}
	wantRight := []config.Widget{config.WidgetCost, config.WidgetUsage, config.WidgetLimits}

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
	c.key(tea.KeyMsg{Type: tea.KeyShiftDown})
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.statuslineEdit == nil || c.displayStatusline().Left[0] != config.WidgetCost || c.cfg.UI.Statusline.Left[0] != config.WidgetModel || !strings.Contains(c.View(), "not saved") {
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
	c.key(tea.KeyMsg{Type: tea.KeyTab})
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
	c.key(tea.KeyMsg{Type: tea.KeyShiftDown})

	if got := c.status(); got != " topic (my tree) · model-primary" {
		t.Fatal(got)
	}

	c.key(tea.KeyMsg{Type: tea.KeyUp}) // Select Git.
	c.key(tea.KeyMsg{Type: tea.KeyRight})

	if got := c.status(); !strings.HasPrefix(got, "model-primary ") || !strings.HasSuffix(got, " topic (my tree)") {
		t.Fatal(got)
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if got := c.status(); got != original {
		t.Fatal(got)
	}
}

func TestStatuslinePanelToggleAndReset(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Statusline = config.Statusline{Left: []config.Widget{}, Right: []config.Widget{}}
	c.openStatuslineEditor()
	c.Update(tea.KeyMsg{Type: tea.KeySpace})

	if !strings.Contains(ansi.Strip(c.View()), "❯ [x] Model → Left") || c.status() != "model-primary" {
		t.Fatal(c.View())
	}

	c.Update(tea.KeyMsg{Type: tea.KeySpace})

	if c.statusRows() != 0 {
		t.Fatal(c.View())
	}

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	l, r := c.displayStatusline().Widgets()

	dl, dr := (config.Statusline{}).Widgets()
	if !slices.Equal(l, dl) || !slices.Equal(r, dr) {
		t.Fatal(l, r)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if c.statusRows() != 0 {
		t.Fatal("reset persisted after cancel")
	}
}

func TestStatuslinePanelResizeAndMouse(t *testing.T) {
	c := testChat(t)
	c.openStatuslineEditor()
	c.view.MouseWheelEnabled = true
	click := tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 44, Y: 2}
	c.Update(click)

	if c.displayStatusline().Has(config.WidgetContext) || !strings.Contains(ansi.Strip(c.View()), "❯ [ ] Context") {
		t.Fatal(c.View())
	}

	c.Update(click)
	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})

	if !strings.Contains(ansi.Strip(c.View()), "❯ [x] Cost") {
		t.Fatal(c.View())
	}

	for _, size := range []tea.WindowSizeMsg{{Width: 35, Height: 10}, {Width: 12, Height: 5}, {Width: 48, Height: 10}, {Width: 80, Height: 20}} {
		c.Update(size)

		for range config.StatuslineWidgets() {
			screen := ansi.Strip(c.View())

			rows := strings.Split(screen, "\n")
			if size.Height >= 18 && (!strings.HasPrefix(rows[0], "╭─ Toki · Configure status line") || !strings.HasPrefix(rows[size.Height-4], "╰")) {
				t.Fatal(screen)
			}

			if len(rows) != size.Height || strings.Count(screen, "❯") != 1 {
				t.Fatal(size, screen)
			}

			for _, row := range rows {
				if ansi.StringWidth(row) > size.Width {
					t.Fatal(size, row)
				}
			}

			c.Update(tea.KeyMsg{Type: tea.KeyDown})
		}
	}
}

func TestStatuslineRegroupsOnFocusChange(t *testing.T) {
	c := testChat(t)
	c.openStatuslineEditor()
	e := c.statuslineEdit
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }
	check := func(group int, selected config.Widget, moved config.Widget, destination int) {
		t.Helper()

		found := slices.ContainsFunc(e.groups[destination], func(item statuslineItem) bool { return item.widget == moved })
		if !found || e.group != group || e.groups[group][e.index].widget != selected {
			t.Fatal(c.View())
		}
	}

	press(tea.KeyDown)
	press(tea.KeySpace)
	check(statusLeft, config.WidgetEffort, config.WidgetEffort, statusLeft)
	press(tea.KeyDown)
	check(statusLeft, config.WidgetGit, config.WidgetEffort, statusDisabled)
	press(tea.KeyTab)
	press(tea.KeySpace)
	press(tea.KeyTab)
	check(statusDisabled, config.WidgetUsage, config.WidgetContext, statusDisabled)
	press(tea.KeySpace)
	press(tea.KeyDown)
	check(statusDisabled, config.WidgetCWD, config.WidgetUsage, statusLeft)
}

func TestStatuslineMouseRegroupsBeforeTogglingTarget(t *testing.T) {
	c := testChat(t)
	c.openStatuslineEditor()
	c.view.MouseWheelEnabled = true

	for _, y := range []int{2, 3} {
		c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 6, Y: y})
	}

	e := c.statuslineEdit
	if !slices.Contains(e.groups[statusDisabled], statuslineItem{widget: config.WidgetModel}) || !strings.Contains(ansi.Strip(c.View()), "❯ [ ] Reasoning") {
		t.Fatal(c.View())
	}
}
