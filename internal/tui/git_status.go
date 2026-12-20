// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/config"
)

type gitStatus struct{ branch, worktree string }

func (c *chat) refreshGit() tea.Cmd {
	s := c.cfg.UI.Statusline
	branch, worktree := s.Has(config.WidgetGitBranch), s.Has(config.WidgetGitWorktree)
	dir := c.cfg.Paths.Project

	if c.checkingGit || dir == "" || !branch && !worktree {
		return nil
	}

	c.checkingGit = true
	ctx := c.ctx

	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()

		return readGitStatus(ctx, dir, branch, worktree)
	}
}

func readGitStatus(ctx context.Context, dir string, branch, worktree bool) gitStatus {
	git := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir

		out, err := cmd.Output()
		if err != nil {
			return ""
		}

		return strings.TrimSuffix(string(out), "\n")
	}

	var status gitStatus

	if branch {
		ref := git("symbolic-ref", "--quiet", "HEAD")
		if ref != "" {
			status.branch = strings.TrimPrefix(ref, "refs/heads/")
		} else if commit := git("rev-parse", "--short", "HEAD"); commit != "" {
			status.branch = commit + " (detached)"
		}
	}

	if worktree {
		paths := strings.Split(git("rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel"), "\n")
		if len(paths) == 3 && paths[0] != paths[1] {
			status.worktree = filepath.Base(paths[2])
		}
	}

	return status
}
