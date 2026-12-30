// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
)

func TestResumeEmptyProject(t *testing.T) {
	c := testChat(t)
	c.setInput("/resume")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.browser == nil || !strings.Contains(c.View(), "Tab All projects") {
		t.Fatal(c.View())
	}
}

func TestBrowserProjectKeys(t *testing.T) {
	list := []agent.Summary{
		{ID: "chat-10001", Project: "/alpha", Title: "First"},
		{ID: "chat-10001", Project: "/beta", Title: "Second", Pinned: true},
		{ID: "chat-2", Project: "/beta", Directory: "/worktrees/topic", Parent: "chat-10001", Title: "Fix"},
	}

	refs := sessionChoices(list, "First", false, true)
	if len(refs) != 1 || refs[0].value != "chat-10001" {
		t.Fatal(refs)
	}

	b := newSessionBrowser(t.Context(), nil, list, screenSize{width: 100, height: 20})
	b.allProjects = true
	b.filter("")

	if b.selectedID() != "chat-10001" || b.selectedProject() != "/beta" || !strings.Contains(b.view(""), "Pinned (1)") {
		t.Fatal(b.view(""))
	}

	b.key(tea.KeyMsg{Type: tea.KeyShiftTab})

	if len(b.menu) != 3 || b.selectedProject() != "/beta" || b.selectedID() != "chat-10001" {
		t.Fatal(b.view(""))
	}

	b.key(tea.KeyMsg{Type: tea.KeyDown})

	if !strings.Contains(b.view(""), "Parent: #10001 Second") {
		t.Fatal(b.view(""))
	}

	b.filter("/worktrees/topic")

	if len(b.menu) != 1 || b.selectedID() != "chat-2" || !strings.Contains(b.view(""), "/worktrees/topic") {
		t.Fatal(b.view(""))
	}

	b.filter("/alpha")
	b.key(tea.KeyMsg{Type: tea.KeyCtrlT})

	if len(b.menu) != 1 || b.renameText != "First" {
		t.Fatal(b.view(""))
	}
}

func TestStartupPickerOtherProject(t *testing.T) {
	home := t.TempDir()

	other := filepath.Join(home, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}

	base, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}

	saved, err := agent.OpenSessionAt(home, other, false)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close()

	a, err := saved.Start(agent.Model{ID: "fixture"}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	if err := a.IncludeLocal("fixture", "done"); err != nil {
		t.Fatal(err)
	}

	saved.Close()

	p := newStartupPicker(t.Context(), base, nil, "")
	key := func(k tea.KeyType) { p.Update(tea.KeyMsg{Type: k}) }
	typeText := func(text string) { p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)}) }
	typeText("/other")
	key(tea.KeyTab)

	if p.c.selectedProject() != saved.ProjectDirectory() || p.c.selectedID() != saved.ID() || p.c.query != "/other" {
		t.Fatal(p.View())
	}

	key(tea.KeyCtrlF)
	key(tea.KeyCtrlT)
	key(tea.KeyCtrlU)
	typeText("Renamed")
	key(tea.KeyEnter)

	if !strings.Contains(p.View(), "★ Renamed") {
		t.Fatal(p.View())
	}

	key(tea.KeyTab)

	if len(p.c.sessions) != 0 || p.c.selectedProject() != "" {
		t.Fatal(p.View())
	}

	key(tea.KeyTab)
	key(tea.KeyEnter)

	if p.selected == nil {
		t.Fatal(p.View())
	}

	defer p.selected.Close()

	if p.selected.ID() != saved.ID() || p.selected.ProjectDirectory() != saved.ProjectDirectory() {
		t.Fatal("wrong selection")
	}
}
