// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMoveSessionDirectory(t *testing.T) {
	home := t.TempDir()

	dest := filepath.Join(home, "other project")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}

	a := persistedAgent(t, home)
	s := a.Session()
	old, id := s.dir, s.ID()
	s.Cache = CacheSample{Input: 5000, Read: 4500}

	target, err := s.DirectoryBase("~/other project")
	if err != nil {
		t.Fatal(err)
	}

	s.store = failingStore{}
	if err := a.ChangeDirectory(target, "new rules"); err == nil || s.Cache.DirectoryChanged || s.dir != old || !s.Saved() || s.WorkingDirectory() != home {
		t.Fatal(err, s.dir)
	}

	s.store = nil

	if _, err := latestID(target.root); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(a.outputDir, "keep.log"), []byte("log"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := a.ChangeDirectory(target, "new rules"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal(err)
	}

	if _, err := target.OpenSaved(id); !errors.Is(err, ErrSessionBusy) {
		t.Fatal(err)
	}

	if _, err := OpenSessionAt(home, home, true); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}

	if data, err := os.ReadFile(filepath.Join(a.outputDir, "keep.log")); err != nil || string(data) != "log" {
		t.Fatal(err)
	}

	if output, err := a.RunLocal(t.Context(), "pwd", true); err != nil || !strings.Contains(output, dest) {
		t.Fatal(output, err)
	}

	if len(a.pendingSkills) != 1 || a.pendingSkills[0] != "new rules" {
		t.Fatal(a.pendingSkills)
	}

	s.Close()

	resumed, err := OpenSessionAt(home, dest, true)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()

	if !resumed.Cache.DirectoryChanged || resumed.ID() != id || resumed.WorkingDirectory() != dest || len(resumed.Messages) != len(s.Messages) {
		t.Fatal(resumed.ID(), resumed.WorkingDirectory())
	}
}

func TestWorktreeChatSurvivesRemoval(t *testing.T) {
	home := t.TempDir()
	main, tree := filepath.Join(home, "main"), filepath.Join(home, "topic")

	admin := filepath.Join(main, ".git", "worktrees", "topic")
	for _, path := range []string{admin, tree} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	// Simulate a chat created before linked worktrees were grouped.
	legacy, err := OpenSessionAt(home, tree, false)
	if err != nil {
		t.Fatal(err)
	}

	if err := legacy.ImportConversation("old", []ImportedMessage{{Role: "user", Text: "previous"}}); err != nil {
		t.Fatal(err)
	}

	legacy.Close()

	if err := os.Remove(filepath.Join(legacy.root, "project")); err != nil {
		t.Fatal(err)
	}

	marker := filepath.Join(tree, ".git")
	for file, text := range map[string]string{marker: "gitdir: " + admin, filepath.Join(admin, "gitdir"): marker, filepath.Join(admin, "commondir"): "../.."} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	s, err := OpenSessionAt(home, tree, false)
	if err != nil {
		t.Fatal(err)
	}

	a, err := s.Start(Model{ID: "test"}, "test", nil, "topic-only")
	if err != nil {
		t.Fatal(err)
	}

	if err := a.IncludeLocal("pwd", "fixture"); err != nil {
		t.Fatal(err)
	}

	s.Close()

	base, err := OpenSessionAt(home, main, false)
	if err != nil {
		t.Fatal(err)
	}

	list, err := base.List()
	if err != nil || len(list) != 1 || list[0].Project != main || list[0].Directory != tree {
		t.Fatal(err, list)
	}

	opened, err := base.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}

	if opened.WorkingDirectory() != tree {
		t.Fatal(opened.WorkingDirectory())
	}

	opened.Close()

	all, err := base.ListAll()
	if err != nil || len(all) != 2 {
		t.Fatal(all, err)
	}

	previous, err := base.ProjectBase(tree)
	if err != nil {
		t.Fatal(err)
	}

	migrated, err := previous.OpenSaved(legacy.ID())
	if err != nil {
		t.Fatal(err)
	}

	if migrated.root != base.root || migrated.WorkingDirectory() != tree {
		t.Fatal("wrong migration")
	}

	migrated.Close()

	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}

	restored, err := OpenSessionAt(home, main, true)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()

	if restored.WorkingDirectory() != main || !restored.DirectoryFallback() || strings.Contains(restored.projection()[0].Content, "topic-only") || !strings.Contains(restored.Messages[0].Content, "topic-only") {
		t.Fatal("wrong workspace or instructions")
	}
}

func TestLegacyProjectRegistration(t *testing.T) {
	home := t.TempDir()
	s := persistedAgent(t, home).Session()
	s.Close()

	if err := os.Remove(filepath.Join(s.root, "project")); err != nil {
		t.Fatal(err)
	}

	other, err := OpenSessionAt(home, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}

	list, err := other.ListAll()
	if err != nil || len(list) != 1 || list[0].ID != s.ID() {
		t.Fatal(list, err)
	}

	if _, err := other.ProjectBase(list[0].Project); err == nil {
		t.Fatal("unknown project opened")
	}

	if _, err := OpenSessionAt(home, home, false); err != nil {
		t.Fatal(err)
	}

	list, err = other.ListAll()
	if err != nil || len(list) != 1 || list[0].Project != home {
		t.Fatal(list, err)
	}
}
