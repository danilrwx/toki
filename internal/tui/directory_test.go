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

func TestResumeAndChangeDirectory(t *testing.T) {
	c := localChat(t)
	home := c.agent.Session().WorkingDirectory()
	c.cfg.Paths.Home = home
	c.cfg.Paths.Project = home

	c.cfg.Paths.Config = filepath.Join(home, "config")
	defer func() { c.agent.Session().Close(); _ = c.catalogs.Close() }()

	other := filepath.Join(home, "another")

	dest := filepath.Join(home, "with space")
	for _, dir := range []string{other, dest} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("instructions: "+filepath.Base(dir)), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	s, err := agent.OpenSessionAt(home, other, false)
	if err != nil {
		t.Fatal(err)
	}

	a, err := s.Start(c.cfg.Models["main"], "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	if err := a.IncludeLocal("pwd", "fixture"); err != nil {
		t.Fatal(err)
	}

	s.Close()

	key := func(k tea.KeyType) { c.key(tea.KeyMsg{Type: k}) }

	c.setInput("/resume")
	key(tea.KeyEnter)
	key(tea.KeyTab)
	key(tea.KeyEnter)

	check := func(dir string) {
		t.Helper()

		active := c.agent.Session()
		if active.ID() != s.ID() || active.WorkingDirectory() != dir || c.cfg.Paths.Project != dir {
			t.Fatal(dir, c.View())
		}

		if got, err := c.workspace.Startup(nil); err != nil || !strings.Contains(got, "instructions: "+filepath.Base(dir)) {
			t.Fatal(got, err)
		}

		if out, err := c.agent.RunLocal(t.Context(), "pwd", true); err != nil || !strings.Contains(out, dir) {
			t.Fatal(out, err)
		}
	}
	check(other)
	c.setInput("/cd ../with space")
	key(tea.KeyEnter)
	check(dest)
	c.setInput("/cd missing")
	key(tea.KeyEnter)
	check(dest)
	c.setInput("@AGENTS")

	if len(c.menu) != 1 || c.menu[0].value != "AGENTS.md" {
		t.Fatal(c.menu)
	}
}
