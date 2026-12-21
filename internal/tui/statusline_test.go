// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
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

func TestPreviewUsage(t *testing.T) {
	c := testChat(t)

	c.cfg.UI.Statusline = config.Statusline{Left: []config.Widget{config.WidgetUsage, config.WidgetCost}, Right: []config.Widget{}}
	if cmd := c.openStatuslineEditor(); cmd != nil || c.status() != "Σ ↑0/0 ↓0 · $0" {
		t.Fatal(c.status())
	}

	c.agent.Session().Total = agent.Usage{Requests: 1}
	if got := c.status(); got != "Σ — · $—" {
		t.Fatal(got)
	}

	c.agent.Session().Total = agent.Usage{Requests: 1, Complete: true, Input: 300, Output: 40}
	if got := c.status(); got != "Σ ↑300 ↓40 · $—" {
		t.Fatal(got)
	}

	c.statuslineKey("esc")

	if got := c.status(); got != "" {
		t.Fatal(got)
	}

	c.agent.Session().Total = agent.Usage{Requests: 2, Complete: true, CacheKnown: true, Input: 300, Cached: 100, Output: 40, CostKnown: true, Cost: 0.03}
	c.openStatuslineEditor()

	if got := c.status(); got != "Σ ↑200/100 ↓40 · ~$0.0300" {
		t.Fatal(got)
	}

	c.width = 24
	if !strings.Contains(ansi.Strip(c.View()), "Σ ↑200/100 ↓40") {
		t.Fatal(c.View())
	}
}

func TestPreviewLimits(t *testing.T) {
	c := testChat(t)
	c.cfg.Models["main"] = agent.Model{ID: "test", ChatGPT: true}
	c.readLimits = func(context.Context) (agent.Limits, error) {
		return agent.Limits{Weekly: agent.Quota{Remaining: 42, Seen: time.Now()}}, nil
	}

	cmd := c.openStatuslineEditor()
	if cmd == nil || !strings.Contains(c.status(), "Limits …") {
		t.Fatal(c.status())
	}

	if c.refreshPreview() != nil {
		t.Fatal("overlapping limits checks")
	}

	c.Update(cmd())

	if !strings.Contains(c.status(), "42% left") || c.refreshPreview() != nil {
		t.Fatal(c.status())
	}

	c.statuslineKey("tab")
	c.statuslineKey("down")
	c.statuslineKey("down")
	c.statuslineKey(" ")

	c.lastLimits = time.Time{}
	if c.refreshPreview() != nil {
		t.Fatal("limits disabled")
	}

	cmd = c.statuslineKey(" ")
	if cmd == nil {
		t.Fatal("missing limits refresh")
	}

	c.Update(cmd())
	c.lastLimits = time.Time{}
	off := false

	c.cfg.UI.SubscriptionRefresh = &off
	if c.refreshPreview() != nil {
		t.Fatal("ignored refresh preference")
	}
}

func TestWidgetColorLayout(t *testing.T) {
	c := testChat(t)
	if widgetColor(config.WidgetModel) == widgetColor(config.WidgetEffort) {
		t.Fatal("model and reasoning should have distinct accents")
	}

	for _, width := range []int{14, 36, 80} {
		c.width = width
		c.cfg.NoColor = false
		styled := c.status()
		c.cfg.NoColor = true

		plain := c.status()
		if ansi.Strip(styled) != plain || ansi.StringWidth(styled) > width {
			t.Fatalf("width %d: %q vs %q", width, styled, plain)
		}

		if _, widget := c.statusAt(0); widget != config.WidgetModel {
			t.Fatal(widget)
		}
	}
}

func TestPressureColors(t *testing.T) {
	for _, tc := range []struct {
		used float64
		want lipgloss.ANSIColor
	}{{0, green}, {49.9, green}, {50, blue}, {79.9, blue}, {80, gold}, {94.9, gold}, {95, red}, {105, red}} {
		if got := pressureColor(tc.used); got != tc.want {
			t.Errorf("%g%% used: got %v, want %v", tc.used, got, tc.want)
		}
	}

	now := time.Now()

	limits := agent.Limits{FiveHour: agent.Quota{Remaining: 4, Seen: now}, Weekly: agent.Quota{Remaining: 90, Seen: now}}
	if got := formatLimits(limits, now, limitColored); got != ink(red, "5h 4%")+" · "+ink(green, "7d 90%")+" left" {
		t.Fatal(got)
	}
}
