// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/diag"
)

func TestDiagnosticPanelShowsJSONLWithoutDisturbingDraft(t *testing.T) {
	c := testChat(t)
	c.Update(tea.WindowSizeMsg{Width: 160, Height: 20})
	c.diag = diag.NewRecorder(20)
	c.setInput("my draft")

	c.Update(diag.Event{At: time.Unix(1, 0), Code: diag.TurnStart, Session: "chat-1", Turn: 1})
	c.Update(diag.Event{At: time.Unix(2, 0), Code: diag.ToolDone, Session: "chat-1", Turn: 1, Tool: diag.BashTool, Outcome: diag.Failed, Reason: diag.ToolFailedReason})
	c.Update(tea.KeyMsg{Type: tea.KeyF12})

	view := c.View()
	if !strings.Contains(view, `"event":"turn.start"`) || !strings.Contains(view, `"tool":"bash"`) || strings.Count(view, "\n") != c.height-1 {
		t.Fatal(view)
	}

	if c.editor.Value() != "my draft" {
		t.Fatal("diagnostic panel changed the draft")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyUp})

	if !strings.Contains(c.View(), "Diagnostics") {
		t.Fatal("panel closed on scroll")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if c.diagOpen || !strings.Contains(c.View(), "my draft") {
		t.Fatal(c.View())
	}

	c.setInput("/diag")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if !c.diagOpen || !strings.Contains(c.View(), `"event":"turn.start"`) {
		t.Fatal(c.View())
	}
}

func TestDiagnosticCommandUnavailableWithoutRecorder(t *testing.T) {
	c := testChat(t)
	c.Update(tea.KeyMsg{Type: tea.KeyF12})

	if c.diagOpen {
		t.Fatal("F12 opened diagnostics without a recorder")
	}

	c.setInput("/diag")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if c.diagOpen || !strings.Contains(c.content, "development builds") {
		t.Fatal(c.View())
	}
}

func TestDiagnosticPanelScrollsWrapAndLiveUpdates(t *testing.T) {
	c := testChat(t)
	c.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	c.diag = diag.NewRecorder(500)
	c.setInput("draft")

	for i := 1; i <= 30; i++ {
		c.Update(diag.Event{Code: diag.ToolStart, Session: "s-" + string(rune('a'+i%26)), Turn: i, Tool: diag.BashTool})
	}

	c.Update(tea.KeyMsg{Type: tea.KeyF12})

	if !strings.Contains(c.View(), "s-") || strings.Count(c.View(), "\n") != c.height-1 {
		t.Fatal(c.View())
	}

	latest := c.View()
	c.Update(tea.KeyMsg{Type: tea.KeyPgUp})

	older := c.View()
	if older == latest {
		t.Fatal("PgUp did not scroll diagnostic panel")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyHome})

	if !strings.Contains(c.View(), `"turn":1`) || c.editor.Value() != "draft" {
		t.Fatal(c.View(), c.editor.Value())
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEnd})

	if !strings.Contains(c.View(), `"turn":30`) || c.editor.Value() != "draft" {
		t.Fatal(c.View(), c.editor.Value())
	}

	c.Update(diag.Event{Code: diag.TurnDone, Turn: 31, Outcome: diag.OK})

	if !strings.Contains(c.View(), `"turn":31`) {
		t.Fatal("live diagnostic event did not refresh open panel")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyF12})

	if c.diagOpen || !strings.Contains(c.View(), "draft") {
		t.Fatal("F12 did not close diagnostics without losing draft")
	}

	c.Update(tea.WindowSizeMsg{Width: 24, Height: 8})
	c.Update(tea.KeyMsg{Type: tea.KeyF12})

	view := c.View()
	if w := ansiMaxWidth(view); w > 24 {
		t.Fatalf("diagnostic panel overflowed width: %d\n%s", w, view)
	}

	lines := strings.Split(view, "\n")
	if len(lines) != c.height || len(lines) == 0 {
		t.Fatalf("wrong panel height: %d, want %d", len(lines), c.height)
	}
}

func ansiMaxWidth(view string) int {
	max := 0

	for _, line := range strings.Split(view, "\n") {
		w := 0
		// Strip ANSI escapes conservatively for width checks.
		inEscape := false

		for _, r := range line {
			if r == '\x1b' {
				inEscape = true
				continue
			}

			if inEscape {
				if r == 'm' {
					inEscape = false
				}

				continue
			}

			w++
		}

		if w > max {
			max = w
		}
	}

	return max
}

func TestDiagnosticEventBeforeOpeningPanelDoesNotScrollStale(t *testing.T) {
	c := testChat(t)

	c.diag = diag.NewRecorder(100)
	for i := 1; i <= 50; i++ {
		c.Update(diag.Event{Code: diag.ToolStart, Turn: i})
	}

	c.setInput("/diag")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if !strings.Contains(c.View(), `"turn":50`) {
		t.Fatal("opened panel not anchored to latest event")
	}

	c.Update(diag.Event{Code: diag.TurnDone, Turn: 51, Outcome: diag.OK})

	if !strings.Contains(c.View(), `"turn":51`) {
		t.Fatal("panel did not follow latest event while at tail")
	}
}

func TestDiagnosticPanelKeysAndHelpers(t *testing.T) {
	c := testChat(t)
	c.Update(tea.WindowSizeMsg{Width: 100, Height: 12})

	c.diag = diag.NewRecorder(100)
	for i := 1; i <= 40; i++ {
		c.Update(diag.Event{Code: diag.ToolStart, Turn: i, Tool: diag.BashTool})
	}

	// Nil recorder and helpers stay safe.
	empty := testChat(t)
	if empty.diagLines() != nil {
		t.Fatal("nil recorder returned lines")
	}

	if got := splitVisual("x", 0); len(got) != 1 || got[0] != "x" {
		t.Fatal(got)
	}

	if got := splitLines(""); len(got) != 1 || got[0] != "" {
		t.Fatal(got)
	}

	if got := splitLines("a\nb\n"); len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "" {
		t.Fatal(got)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyF12})

	if !c.diagOpen {
		t.Fatal("F12 did not open panel")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyDown})
	c.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	c.Update(tea.KeyMsg{Type: tea.KeyUp})
	c.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	c.Update(tea.KeyMsg{Type: tea.KeyHome})
	c.Update(tea.KeyMsg{Type: tea.KeyUp})
	c.Update(tea.KeyMsg{Type: tea.KeyEnd})
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlC})

	if c.diagOpen {
		t.Fatal("Ctrl+C did not close panel")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyF12})
	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x"), Paste: true})

	if !c.diagOpen {
		t.Fatal("paste closed diagnostic panel")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})

	if c.diagOpen {
		t.Fatal("q did not close panel")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyF12})
	c.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if c.diagOpen {
		t.Fatal("Esc did not close panel")
	}
}

func TestDiagnosticPanelEmptyState(t *testing.T) {
	c := testChat(t)
	c.diag = diag.NewRecorder(10)
	c.setInput("/diag")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if !c.diagOpen || !strings.Contains(c.View(), "No diagnostic events yet.") || !strings.Contains(c.View(), "0 events") {
		t.Fatal(c.View())
	}

	c.Update(tea.KeyMsg{Type: tea.KeyF12})
	c.Update(tea.KeyMsg{Type: tea.KeyF12})

	if !c.diagOpen || c.diagOffset != 0 {
		t.Fatal("F12 did not reopen empty panel")
	}
}

func TestDiagnosticObserverFollowsOpenedChat(t *testing.T) {
	c := testChat(t)
	c.diag = diag.NewRecorder(50)
	c.onDiag = c.diag.Add

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"first"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer server.Close()

	home := t.TempDir()
	open := func(id string) *agent.Agent {
		t.Helper()

		s, err := agent.OpenSessionAt(home, home, false)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(s.Close)

		a, err := s.Start(agent.Model{ID: id, URL: server.URL, NoAuth: true}, id, nil, "")
		if err != nil {
			t.Fatal(err)
		}

		return a
	}
	c.open(open("next"))

	if _, err := c.agent.Turn(t.Context(), "hello"); err != nil {
		t.Fatal(err)
	}

	events := c.diag.Events()
	if len(events) == 0 || events[0].Code != diag.TurnStart || events[len(events)-1].Code != diag.TurnDone {
		t.Fatalf("observer not attached to opened chat: %v", events)
	}

	for _, e := range events {
		if e.Session != c.agent.Session().ID() {
			t.Fatalf("wrong session correlation: %+v", e)
		}
	}

	// Switching away and back must attach a fresh observer without duplicating history.
	oldEvents := len(events)

	c.open(open("other"))

	if _, err := c.agent.Turn(t.Context(), "next"); err != nil {
		t.Fatal(err)
	}

	if got := len(c.diag.Events()); got <= oldEvents {
		t.Fatalf("new chat events not observed: old=%d new=%d", oldEvents, got)
	}
}
