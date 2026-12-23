// Copyright 2026 Toki contributors
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
	"github.com/danilrwx/toki/internal/theme"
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

	const want = "  •        │ ×1 Lookup\n  •        │ ×4 Loop search_posts\n  •        │ ×6 Loop read_post"
	if got := ansi.Strip(c.content); got != want {
		t.Fatalf("compact view:\n%s", got)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})

	full := "  •        │ Lookup" + strings.Repeat("\n  •        │ mcp__loop__search_posts", 4) + strings.Repeat("\n  •        │ mcp__loop__read_post", 6)
	if got := ansi.Strip(c.content); got != full {
		t.Fatalf("expanded view:\n%s", got)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})

	if got := ansi.Strip(c.content); got != full {
		t.Fatalf("detailed view:\n%s", got)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	call("mcp__loop__search_posts")

	if got := ansi.Strip(c.content); got != want+"\n  •        │ ×1 Loop search_posts" {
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
	if strings.Count(got, "Loop read_post") != 5 || strings.Contains(got, "×2") || !strings.Contains(got, "Wiki read_post") || !strings.Contains(got, "│ Bash") {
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

	if ansi.StringWidth(c.content) > 16 || !strings.HasPrefix(ansi.Strip(c.content), "• ×12 ") || !strings.HasSuffix(ansi.Strip(c.content), "…") {
		t.Fatal(c.content)
	}

	c.Update(tea.WindowSizeMsg{Width: 80, Height: 20})

	if got := ansi.Strip(c.content); got != "  •        │ ×12 Loop search_posts" {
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

	const want = `  •        │ ×2 Bash
  •        │ ×3 Lookup
  •        │ ×1 Bash
  •        │ ×4 Loop search_posts
  •        │ ×1 Bash
  •        │ ×6 Loop search_posts`
	if got := ansi.Strip(c.content); got != want {
		t.Fatal(got)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	c.Update(agent.ToolEvent{Name: "bash", Command: "cat main.go"})

	if got := ansi.Strip(c.view.View()); !strings.HasPrefix(got, "  •        │ Bash cat main.go") || strings.Contains(got, "Loop") {
		t.Fatal(got)
	}
}

func TestToolColumnWidth(t *testing.T) {
	c := testChat(t)
	for _, name := range []string{"bash", "tool_search", "mcp__kaiten__get_card"} {
		c.Update(agent.ToolEvent{Name: name, Command: "pwd"})
	}

	const want = `  •        │ Bash
  •        │ Lookup
  •        │ Kaiten get_card`
	if got := ansi.Strip(c.content); got != want {
		t.Fatal(got)
	}

	c.view.Width = 15
	c.Update(agent.ToolEvent{Name: "mcp__very_long_server__search"})

	if got := ansi.Strip(c.content); !strings.HasPrefix(got, "• Bash\n• Lookup") {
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
	if line != "  ✗   2.0s │ ×2 Loop search" {
		t.Fatal(line)
	}

	call := agent.ToolRecord{Name: "mcp__loop__search", Finished: &agent.ToolFinished{Elapsed: time.Second, Success: true}}

	line = ansi.Strip(toolLabel(call, 32))
	if !strings.HasPrefix(line, "✓ MCP   loop · search") || !strings.HasSuffix(line, "1.0s") || ansi.StringWidth(line) != 32 {
		t.Fatal(line)
	}
}

func TestToolLabelsShareColor(t *testing.T) {
	if os.Getenv("TOKI_TOOL_COLOR_TEST") == "1" {
		lipgloss.SetColorProfile(termenv.ANSI)

		c := testChat(t)

		for _, details := range []bool{false, true} {
			for _, done := range []int{0, 1} {
				const name = "mcp__kaiten__get_card"

				entries := []entry{{mcp: true, calls: []string{name}, tools: toolSummary{done: done}}}

				line := toolBlock(entries, 80, true, details, false, theme.Appearance{})
				if !strings.Contains(line, ink(blue, name)) {
					t.Fatalf("MCP name color (details=%t, done=%d): %q", details, done, line)
				}
			}
		}

		for _, name := range []string{"bash", "tool_search", "mcp__kaiten__create_comment"} {
			c.Update(agent.ToolEvent{Name: name, Command: "pwd"})
			c.Update(agent.ToolFinished{Name: name, Success: true, Elapsed: time.Second})
		}

		lines := strings.Split(c.content, "\n")
		if len(lines) != 3 {
			t.Fatalf("got %d lines: %q", len(lines), c.content)
		}

		for i, label := range []string{"Bash", "Lookup", "Kaiten"} {
			if !strings.Contains(lines[i], ink(blue, label)) || !strings.Contains(lines[i], ink(green, "✓")) {
				t.Fatalf("unexpected styling: %q", lines[i])
			}
		}

		if !strings.Contains(lines[2], terminal.Dim.Render("create_comment")) {
			t.Fatalf("tool call is not dim: %q", lines[2])
		}

		for _, name := range []string{"bash", "tool_search", "mcp__kaiten__create_comment"} {
			line := toolLabel(agent.ToolRecord{Name: name, Command: "pwd", Finished: &agent.ToolFinished{Success: true}}, 80)

			label := "MCP"

			switch name {
			case "bash":
				label = "Bash"
			case "tool_search":
				label = "Lookup"
			}

			detail := map[string]string{"bash": "pwd", "mcp__kaiten__create_comment": "kaiten · create_comment"}[name]
			if (detail != "" && !strings.Contains(line, terminal.Dim.Render(detail))) || !strings.Contains(line, ink(blue, label)) || !strings.Contains(line, ink(green, "✓")) || strings.Contains(line, "tool_search") {
				t.Fatalf("unexpected panel styling: %q", line)
			}
		}

		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestToolLabelsShareColor$")

	cmd.Env = append(os.Environ(), "TOKI_TOOL_COLOR_TEST=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("color test: %v\n%s", err, output)
	}
}

func TestToolDetailsWhileRunning(t *testing.T) {
	c := testChat(t)
	script := "python3 - <<'PY'\nprint(\"hello\")\nPY"
	c.Update(agent.ToolEvent{Name: "bash", Command: script})
	c.Update(agent.ToolEvent{Name: "mcp__test__read", Arguments: `{"query":"one","limit":2}`})
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})

	compact := ansi.Strip(c.content)
	if !strings.Contains(compact, "python3 - <<'PY' · 3 lines") || strings.Contains(compact, "print(") || strings.Contains(compact, `"query"`) {
		t.Fatal(compact)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})

	detail := ansi.Strip(c.content)
	if !strings.Contains(detail, "python3 - <<'PY'") || !strings.Contains(detail, `print("hello")`) || strings.Contains(detail, `\nprint`) || !strings.Contains(detail, `"query": "one"`) {
		t.Fatal(detail)
	}

	c.Update(agent.ToolFinished{Name: "mcp__test__read", Success: true, Elapsed: time.Second})

	if !strings.Contains(ansi.Strip(c.content), `"query": "one"`) {
		t.Fatal(c.content)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})

	if strings.Contains(ansi.Strip(c.content), "print(") {
		t.Fatal(c.content)
	}
}

func TestToolArgumentsHideSecretsAndControlCodes(t *testing.T) {
	if got := safeToolArguments("{\"text\":\"hello\"}\x1b[2J"); strings.Contains(got, "\x1b") {
		t.Fatal(got)
	}

	if got := safeToolArguments(`{"password":"secret-password-fixture"}`); strings.Contains(got, "secret-password-fixture") {
		t.Fatal(got)
	}
}

func TestDetailedToolSyntaxColors(t *testing.T) {
	if os.Getenv("TOKI_DETAIL_COLOR_TEST") == "1" {
		lipgloss.SetColorProfile(termenv.ANSI)

		const (
			body   = "from pathlib import Path\nprint('`yaml:\"shell_only\"`')\nprint(\"$x\")"
			script = "python3 - <<'PY'\n" + body + "\nPY\necho 'done'"
		)

		for _, original := range []bool{false, true} {
			var view shellView

			colored, _ := view.render("$ "+script, 80, false, theme.Appearance{OriginalTools: original})

			indent := func(s string) string { return strings.ReplaceAll(s, "\n", "\n  ") }
			if ansi.Strip(colored) != "  $ "+indent(script) || !strings.HasSuffix(colored, terminal.HighlightCode("bash", "echo 'done'")) {
				t.Fatalf("heredoc changed Bash highlighting: %q", colored)
			}

			for _, line := range strings.Split(body+"\nPY", "\n") {
				if !strings.Contains(colored, "\x1b[32m"+line+"\x1b[0m") {
					t.Fatalf("expected green heredoc line %q in %q", line, colored)
				}
			}
		}

		entries := []entry{{calls: []string{"$ for x in one; do\n  echo \"$x\"\ndone"}}, {mcp: true, calls: []string{"mcp__test__read"}, arguments: "{\n  \"query\": \"hello\"\n}"}}
		highlighted := toolBlock(entries, 80, true, true, false, theme.Appearance{})
		plain := toolBlock(entries, 80, true, true, false, theme.Appearance{PlainTools: true})
		noColor := toolBlock(entries, 80, true, true, true, theme.Appearance{})

		monochrome := toolBlock(entries, 80, true, true, false, theme.Appearance{Monochrome: true})
		if !strings.Contains(highlighted, "\x1b[35m") || ansi.Strip(highlighted) != ansi.Strip(plain) || plain != noColor || plain != monochrome {
			t.Fatalf("highlighted=%q plain=%q", highlighted, plain)
		}

		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestDetailedToolSyntaxColors$")

	cmd.Env = append(os.Environ(), "TOKI_DETAIL_COLOR_TEST=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("color test: %v\n%s", err, output)
	}
}

func TestDetailedToolCallsAreSeparate(t *testing.T) {
	c := testChat(t)
	c.Update(agent.ToolEvent{Name: "bash", Command: "echo one"})
	c.Update(agent.ToolFinished{Name: "bash", Success: true, Elapsed: time.Second})
	c.Update(agent.ToolEvent{Name: "bash", Command: "echo two"})
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})

	text := ansi.Strip(c.content)
	if !strings.Contains(text, "✓   1.0s │ Bash  1/2") || !strings.Contains(text, "•        │ Bash  2/2") || !strings.Contains(text, "$ echo one\n\n") {
		t.Fatal(text)
	}
}

func TestMCPCallDetailCycle(t *testing.T) {
	c := testChat(t)

	const name = "mcp__kaiten__kaiten_get_card"
	for _, args := range []string{`{"card_id":12}`, `{"card_id":34}`} {
		c.Update(agent.ToolEvent{Name: name, Arguments: args})
		c.Update(agent.ToolFinished{Name: name, Success: true, Elapsed: time.Second})
	}

	grouped := ansi.Strip(c.content)
	if !strings.HasSuffix(grouped, "│ ×2 Kaiten get_card") {
		t.Fatal(grouped)
	}

	next := func() string {
		c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
		return ansi.Strip(c.content)
	}
	if brief := next(); strings.Count(brief, name) != 2 || strings.Contains(brief, "card_id") {
		t.Fatal(brief)
	}

	parts := strings.Split(next(), name)
	if len(parts) != 3 || !strings.Contains(parts[1], `"card_id": 12`) || !strings.Contains(parts[2], `"card_id": 34`) {
		t.Fatal(parts)
	}

	if got := next(); got != grouped {
		t.Fatal(got)
	}
}

func TestGroupedClockColumn(t *testing.T) {
	for _, elapsed := range []time.Duration{0, time.Second, time.Minute, 99 * time.Hour} {
		status := toolSummary{live: elapsed}
		line := ansi.Strip(status.groupedLine("Kaiten", "get_card", 1, 0, 0, 80, theme.Appearance{}))

		prefix, _, ok := strings.Cut(line, "Kaiten")
		if !ok || ansi.StringWidth(prefix) != 13 {
			t.Fatal(line)
		}
	}
}

func TestToolColumnsAcrossModes(t *testing.T) {
	c := testChat(t)
	c.Update(agent.ToolEvent{Name: "bash", Command: "pwd"})
	c.Update(agent.ToolFinished{Name: "bash", Success: true, Elapsed: time.Second})
	c.Update(agent.ToolEvent{Name: "tool_search"})

	for range 3 {
		text := ansi.Strip(c.content)
		if !strings.HasPrefix(text, "  ✓   1.0s │ Bash") || !strings.Contains(text, "\n  •        │ ") {
			t.Fatal(text)
		}

		c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	}
}

func TestToolCountColumnGrowsWithinBlock(t *testing.T) {
	c := testChat(t)
	call := func(name string) { c.Update(agent.ToolEvent{Name: name}) }
	check := func(want string) {
		t.Helper()

		if got := ansi.Strip(c.content); got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	}

	call("tool_search")

	const single = "  •        │ Lookup"
	check(single)

	call("mcp__loop__search")
	check("  •        │ Lookup\n  •        │ Loop search")

	call("mcp__loop__search")
	check("  •        │ ×1 Lookup\n  •        │ ×2 Loop search")

	for range 8 {
		call("mcp__loop__search")
	}

	check("  •        │ ×1  Lookup\n  •        │ ×10 Loop search")

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	call("tool_search")

	if got := ansi.Strip(c.view.View()); !strings.HasPrefix(got, single) {
		t.Fatal(got)
	}
}

func TestToolCountAndNameAppearance(t *testing.T) {
	entries := []entry{
		{mcp: true, calls: []string{"tool_search"}},
		{mcp: true, calls: []string{"mcp__kaiten__get_card"}},
		{mcp: true, calls: []string{"mcp__kaiten__get_card"}},
	}

	for _, tc := range []struct {
		appearance theme.Appearance
		first      string
	}{
		{theme.Appearance{}, "×1 Lookup"},
		{theme.Appearance{HideSingleToolCount: true}, "   Lookup"},
		{theme.Appearance{ToolColumn: 1}, "×1 Lookup"},
	} {
		want := "  •        │ " + tc.first + "\n  •        │ ×2 Kaiten get_card"
		if got := ansi.Strip(toolBlock(entries, 80, false, false, true, tc.appearance)); got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	}
}
