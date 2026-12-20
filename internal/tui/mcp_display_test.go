// Copyright 2026 Toki contributors
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
)

func TestMCPDisplay(t *testing.T) {
	c := testChat(t)
	call := func(name string) { c.Update(agent.ToolEvent{Name: name}) }
	call("tool_search")

	for range 4 {
		call("mcp__loop__search_posts")
	}

	for range 6 {
		call("mcp__loop__read_post")
	}

	const want = "• MCP   tool_search\n• Loop  search_posts ×4\n• Loop  read_post ×6"
	if got := ansi.Strip(c.content); got != want {
		t.Fatalf("compact view:\n%s", got)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})

	full := "• tool_search" + strings.Repeat("\n• mcp__loop__search_posts", 4) + strings.Repeat("\n• mcp__loop__read_post", 6)
	if got := ansi.Strip(c.content); got != full {
		t.Fatalf("expanded view:\n%s", got)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	call("mcp__loop__search_posts")

	if got := ansi.Strip(c.content); got != want+"\n• Loop  search_posts" {
		t.Fatal(got)
	}
}

func TestMCPBoundaries(t *testing.T) {
	c := testChat(t)
	read := agent.ToolEvent{Name: "mcp__loop__read_post"}
	c.Update(read)
	c.Update(agent.ToolEvent{Name: "mcp__wiki__read_post"})
	c.Update(read)
	c.Update(agent.ToolEvent{Commentary: "Checking"})
	c.Update(read)
	c.Update(agent.ToolEvent{Name: "bash", Command: "pwd"})
	c.Update(read)
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	c.Update(read)

	got := ansi.Strip(c.content)
	if strings.Count(got, "Loop  read_post") != 5 || strings.Contains(got, "×2") || !strings.Contains(got, "Wiki  read_post") || !strings.Contains(got, "Tool ×1") {
		t.Fatal(got)
	}

	c.setInput("/search mcp__wiki__read_post")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if !c.expanded || !strings.Contains(ansi.Strip(c.View()), "mcp__wiki__read_post") {
		t.Fatal(c.View())
	}
}

func TestMCPResize(t *testing.T) {
	c := testChat(t)
	for range 12 {
		c.Update(agent.ToolEvent{Name: "mcp__loop__search_posts"})
	}

	c.Update(tea.WindowSizeMsg{Width: 16, Height: 12})

	if ansi.StringWidth(c.content) > 16 || !strings.HasSuffix(ansi.Strip(c.content), "… ×12") {
		t.Fatal(c.content)
	}

	c.Update(tea.WindowSizeMsg{Width: 80, Height: 20})

	if got := ansi.Strip(c.content); got != "• Loop  search_posts ×12" {
		t.Fatal(got)
	}
}
