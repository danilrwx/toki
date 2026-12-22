// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/theme"
)

func TestLayoutBash(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"chains", `cd /tmp; echo ok && go test ./... || printf fail | tail -2`, "cd /tmp\necho ok &&\n  go test ./... ||\n  printf fail |\n  tail -2"},
		{"quotes", `echo 'a;b && c' "d||e"; echo done`, "echo 'a;b && c' \"d||e\"\necho done"},
		{"nested", `echo "$(printf 'a;b' && echo nested)"; echo end`, "echo \"$(printf 'a;b' && echo nested)\"\necho end"},
		{"compound", `for i in a b; do echo "$i"; done; echo end`, "for i in a b; do\n  echo \"$i\"\ndone\necho end"},
		{"heredoc", "cat <<'EOF'; echo done\na;b && c\nEOF\n", "cat <<'EOF'\na;b && c\nEOF\necho done"},
		{"empty heredoc", "cat <<EOF; echo done\nEOF\n", "cat <<EOF\nEOF\necho done"},
		{"after heredoc", "python3 - <<'PY'\nprint('a;b')\nPY\ngofmt -w a.go; go test ./... && echo done", "python3 - <<'PY'\nprint('a;b')\nPY\ngofmt -w a.go\ngo test ./... &&\n  echo done"},
		{"if", `if command -v tk && cmp a b; then echo yes; else echo no; fi; echo end`, "if command -v tk &&\n  cmp a b; then\n  echo yes\nelse\n  echo no\nfi\necho end"},
		{"elif", `if a; then b; elif c && d; then e; else f; fi`, "if a; then\n  b\nelif c &&\n  d; then\n  e\nelse\n  f\nfi"},
		{"nested if", `if a; then if b; then echo yes; fi; else echo no; fi`, "if a; then\n  if b; then\n    echo yes\n  fi\nelse\n  echo no\nfi"},
		{"if comments", "if a; then # keep\n echo yes\nelse # other\n echo no\nfi", "if a; then # keep\n  echo yes\nelse # other\n  echo no\nfi"},
		{"comment", "echo yes; # explanation\necho no", "echo yes # explanation\necho no"},
		{"existing newline", "echo yes &&\n echo no", "echo yes &&\n  echo no"},
		{"incomplete", `echo 'broken; x`, `echo 'broken; x`},
		{"unicode", `echo 'привет'; echo 'мир'`, "echo 'привет'\necho 'мир'"},
		{"function", `f() { while test -f flag; do sleep 1; done; }`, "f() {\n  while test -f flag; do\n    sleep 1\n  done\n}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := layoutBash(tc.input, 2); got != tc.want {
				t.Fatalf("got %q; want %q", got, tc.want)
			}

			if got := layoutBash(tc.want, 2); got != tc.want {
				t.Fatalf("layout not stable: %q", got)
			}
		})
	}

	long := strings.Repeat("x", 16<<10) + "; echo done"
	if got := layoutBash(long, 2); got != long {
		t.Fatal("oversized command changed")
	}
}

func TestBashLayoutIsDisplayOnly(t *testing.T) {
	c := testChat(t)
	original := `echo 'a;b'; echo ok && echo done`
	c.Update(agent.ToolEvent{Name: "bash", Command: original})
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})

	if got := ansi.Strip(c.content); !strings.Contains(got, "· layout") || !strings.Contains(got, "echo 'a;b'\n") {
		t.Fatal(got)
	}

	if got := c.thread[0].calls[0]; got != "$ "+original {
		t.Fatal(got)
	}

	var copied string

	c.copyText = func(text string) error { copied = text; return nil }
	c.statsPanel = &statsPanel{tools: &toolPanel{expanded: true, calls: []agent.ToolRecord{{Name: "bash", Command: original}}}}

	cmd := c.toolKey("c")
	if cmd == nil {
		t.Fatal("missing clipboard command")
	}

	cmd()

	if copied != original {
		t.Fatalf("copied %q", copied)
	}
}

func TestToolLayoutOptions(t *testing.T) {
	var view shellView

	const command = "$ if a; then b; fi"

	a := theme.Appearance{ToolIndent: 4, ToolMarker: "┃"}

	got, changed := view.render(command, 80, true, a)
	if !changed || !strings.Contains(ansi.Strip(got), "┃     b\n┃ fi") {
		t.Fatal(got)
	}

	a.OriginalTools = true

	got, changed = view.render(command, 80, true, a)
	if changed || ansi.Strip(got) != "┃ "+command {
		t.Fatal(got)
	}
}
