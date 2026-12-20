// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/config"
)

func TestStatuslineWidgets(t *testing.T) {
	c := testChat(t)
	c.git = gitStatus{branch: "feature/界", worktree: "my tree"}
	c.cfg.UI.Statusline = config.Statusline{
		Left:  []config.Widget{config.WidgetGit},
		Right: []config.Widget{config.WidgetModel},
	}

	got := c.status()
	if !strings.HasPrefix(got, " feature/界 (my tree)") || !strings.HasSuffix(got, "model-primary") || ansi.StringWidth(got) != c.width {
		t.Fatal(got)
	}

	c.width = 28
	if got := c.status(); !strings.HasPrefix(got, " feature/界 ") || !strings.HasSuffix(got, "model-primary") || strings.Contains(got, "my tree") {
		t.Fatal(got)
	}

	c.cfg.UI.Statusline = config.Statusline{Left: []config.Widget{}, Right: []config.Widget{config.WidgetGit}}

	c.width = 5

	c.git.branch = "foo\n\x1bbar"
	if got := c.status(); got != " fo…" {
		t.Fatalf("got %q", got)
	}

	c.git = gitStatus{}
	if got := c.status(); got != "" {
		t.Fatal(got)
	}
}

func TestStatuslineBranchAndWorktree(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Statusline = config.Statusline{
		Left:  []config.Widget{config.WidgetGit},
		Right: []config.Widget{},
	}
	c.git = gitStatus{branch: "topic", worktree: "my tree"}

	if got := c.status(); got != " topic (my tree)" {
		t.Fatal(got)
	}

	c.git = gitStatus{branch: "main"}
	if got := c.status(); got != " main" {
		t.Fatal(got)
	}
}

func TestStatuslineHiddenReclaimsRow(t *testing.T) {
	c := testChat(t)
	c.message("", strings.Repeat("older\n", 80))
	c.setInput("draft")
	c.layout()
	height := c.visibleRows()

	c.cfg.UI.Statusline = config.Statusline{Left: []config.Widget{}, Right: []config.Widget{}}
	c.layout()

	rows := strings.Split(ansi.Strip(c.View()), "\n")
	if c.visibleRows() != height+1 || len(rows) != c.height || !strings.Contains(rows[len(rows)-1], "┃ draft") {
		t.Fatal(c.View())
	}
}
