// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/config"
)

type gitResult struct {
	dir    string
	status gitStatus
}

type gitStatus struct{ branch, worktree, dirty, diff, sync string }

func (c *chat) refreshGit() tea.Cmd {
	s := c.displayStatusline()
	dir := c.cfg.Paths.Project

	if c.checkingGit != nil || dir == "" || !s.Has(config.WidgetGit) && !s.Has(config.WidgetGitDiff) && !s.Has(config.WidgetGitDirty) && !s.Has(config.WidgetGitSync) {
		return nil
	}

	c.checkingGit = &s
	ctx := c.ctx

	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()

		return gitResult{dir, readGitWidgets(ctx, dir, s)}
	}
}

func readGitStatus(ctx context.Context, dir string) gitStatus {
	return readGitWidgets(ctx, dir, config.Statusline{})
}

func readGitWidgets(ctx context.Context, dir string, s config.Statusline) gitStatus {
	git := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		cmd.WaitDelay = 100 * time.Millisecond

		out, err := cmd.Output()
		if err != nil {
			return ""
		}

		return strings.TrimSuffix(string(out), "\n")
	}

	var status gitStatus

	ref := git("symbolic-ref", "--quiet", "HEAD")
	if ref != "" {
		status.branch = strings.TrimPrefix(ref, "refs/heads/")
	} else if commit := git("rev-parse", "--short", "HEAD"); commit != "" {
		status.branch = commit + " (detached)"
	}

	paths := strings.Split(git("rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel"), "\n")
	if len(paths) == 3 && paths[0] != paths[1] {
		status.worktree = filepath.Base(paths[2])
	}

	if s.Has(config.WidgetGitDirty) {
		// Without rename detection each NUL-terminated record describes one path.
		raw := git("--no-optional-locks", "status", "--porcelain=v1", "-z", "--no-renames", "-uall")
		if n := strings.Count(raw, "\x00"); n > 0 {
			status.dirty = fmt.Sprintf("● %d", n)
		}
	}

	if s.Has(config.WidgetGitDiff) {
		var add, del int

		for line := range strings.SplitSeq(git("diff", "--no-ext-diff", "--no-textconv", "--numstat", "HEAD", "--"), "\n") {
			fields := strings.SplitN(line, "\t", 3)
			if len(fields) == 3 {
				a, _ := strconv.Atoi(fields[0])
				d, _ := strconv.Atoi(fields[1])
				add += a
				del += d
			}
		}

		if add+del > 0 {
			status.diff = fmt.Sprintf("+%d −%d", add, del)
		}
	}

	if s.Has(config.WidgetGitSync) {
		counts := strings.Fields(git("rev-list", "--count", "--left-right", "HEAD...@{upstream}"))
		if len(counts) == 2 && (counts[0] != "0" || counts[1] != "0") {
			status.sync = "↑" + counts[0] + " ↓" + counts[1]
		}
	}

	return status
}
