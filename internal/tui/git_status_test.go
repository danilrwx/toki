// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/config"
)

func TestGitStatusWorktrees(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}

	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)

	git := func(dir string, args ...string) string {
		t.Helper()

		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir

		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s (%v)", args, out, err)
		}

		return strings.TrimSpace(string(out))
	}

	repo := filepath.Join(root, "repo")
	git(root, "init", "-b", "main", repo)

	if got := readGitStatus(t.Context(), repo); got != (gitStatus{branch: "main"}) {
		t.Fatal(got)
	}

	git(repo, "-c", "user.name=Toki", "-c", "user.email=toki@example.org", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "test")

	if err := os.WriteFile(filepath.Join(repo, "file"), []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	git(repo, "add", "file")

	extra := readGitWidgets(t.Context(), repo, config.Statusline{Left: []config.Widget{config.WidgetGitDiff, config.WidgetGitDirty}})
	if extra.diff != "+1 −0" || extra.dirty != "● 1" {
		t.Fatal(extra)
	}

	linked := filepath.Join(root, "other tree")
	git(repo, "worktree", "add", "-b", "topic", linked)

	sub := filepath.Join(linked, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}

	c := testChat(t)

	c.cfg.Paths.Project = sub

	c.cfg.UI.Statusline.Left = []config.Widget{}
	if c.refreshGit() != nil {
		t.Fatal("Git should not run when neither widget is enabled")
	}

	c.cfg.UI.Statusline.Left = nil

	cmd := c.refreshGit()
	if cmd == nil || c.refreshGit() != nil {
		t.Fatal("expected exactly one in-flight Git check")
	}

	c.Update(cmd())

	if c.git != (gitStatus{branch: "topic", worktree: "other tree"}) {
		t.Fatal(c.git)
	}

	git(linked, "checkout", "--detach")
	hash := git(linked, "rev-parse", "--short", "HEAD")

	c.Update(c.refreshGit()())

	if c.git != (gitStatus{branch: hash + " (detached)", worktree: "other tree"}) {
		t.Fatal(c.git)
	}

	if got := readGitStatus(t.Context(), root); got != (gitStatus{}) {
		t.Fatal(got)
	}
}
