// Copyright 2026 Toki contributors
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"strings"
	"testing"
	"time"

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
	if strings.Count(got, "Loop  read_post") != 5 || strings.Contains(got, "×2") || !strings.Contains(got, "Wiki  read_post") || !strings.Contains(got, "Bash  ×1") {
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

func TestMCPSearchEachCall(t *testing.T) {
	c := testChat(t)
	for _, server := range []string{"loop", "wiki", "loop"} {
		c.Update(agent.ToolEvent{Name: "mcp__" + server + "__read_post"})
	}

	c.setInput("/search read_post")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if len(c.menu) != 3 {
		t.Fatalf("want 3 matches, got %v", c.menu)
	}
}

func TestMCPSearchWrappedName(t *testing.T) {
	c := testChat(t)
	c.Update(tea.WindowSizeMsg{Width: 20, Height: 12})

	for range 12 {
		c.Update(agent.ToolEvent{Name: "mcp__loop__read"})
	}

	c.Update(agent.ToolEvent{Name: "mcp__wiki__search_posts"})
	c.setInput("/search mcp__wiki__search_posts")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if c.picker != "" || !strings.Contains(ansi.Strip(c.view.View()), "mcp__wiki__") {
		t.Fatal(c.View())
	}
}

func TestMixedToolList(t *testing.T) {
	c := testChat(t)
	call := func(name string, n int) {
		for range n {
			c.Update(agent.ToolEvent{Name: name, Command: "pwd"})
		}
	}

	call("bash", 2)
	call("tool_search", 3)
	call("bash", 1)
	call("mcp__loop__search_posts", 4)
	call("bash", 1)
	call("mcp__loop__search_posts", 6)

	const want = `• Bash  ×2
• MCP   tool_search ×3
• Bash  ×1
• Loop  search_posts ×4
• Bash  ×1
• Loop  search_posts ×6`
	if got := ansi.Strip(c.content); got != want {
		t.Fatal(got)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	c.Update(agent.ToolEvent{Name: "bash", Command: "cat main.go"})

	if got := ansi.Strip(c.view.View()); !strings.HasPrefix(got, "• Bash  ×1 · cat main.go") || strings.Contains(got, "Loop") {
		t.Fatal(got)
	}
}

func TestToolStatusColumns(t *testing.T) {
	c := testChat(t)
	for i := range 2 {
		c.Update(agent.ToolEvent{Name: "mcp__loop__search"})
		c.Update(agent.ToolFinished{Name: "mcp__loop__search", Success: i == 0, Elapsed: time.Second})
	}

	line := ansi.Strip(c.content)
	if !strings.HasPrefix(line, "○ Loop  search ×2") || !strings.HasSuffix(line, "2.0s") || ansi.StringWidth(line) != c.view.Width {
		t.Fatal(line)
	}

	call := agent.ToolRecord{Name: "mcp__loop__search", Finished: &agent.ToolFinished{Elapsed: time.Second, Success: true}}

	line = ansi.Strip(toolLabel(call, 32))
	if !strings.HasPrefix(line, "✓ MCP   loop · search") || !strings.HasSuffix(line, "1.0s") || ansi.StringWidth(line) != 32 {
		t.Fatal(line)
	}
}
