// Copyright 2026 Daniil Antoshin
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

func TestHandoffDraft(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)
	t.Setenv("TEST_KEY", "fake")

	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools    json.RawMessage
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}

		switch calls.Add(1) {
		case 1:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"original"},"finish_reason":"stop"}]}`)
		case 2, 3:
			if body.Tools != nil || len(body.Messages) != 4 || body.Messages[2].Content != "original" || !strings.Contains(body.Messages[3].Content, "next task") {
				t.Error("bad extraction request")
			}

			if calls.Load() == 2 {
				_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"bad","type":"function","function":{"name":"bash","arguments":"{\"command\":\"touch unexpected\"}"}}]},"finish_reason":"tool_calls"}]}`)
				return
			}

			_, _ = io.WriteString(w, `{"usage":{"prompt_tokens":210,"completion_tokens":10},"choices":[{"message":{"role":"assistant","content":"Inspect main.go"},"finish_reason":"stop"}]}`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()

	c := testChat(t)

	s, err := agent.OpenSessionAt(home, ".", false)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { c.agent.Session().Close() }()

	model := agent.Model{ID: "test", URL: server.URL, KeyEnv: "TEST_KEY"}
	c.cfg.Models["main"] = model

	a, err := s.Start(model, "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	c.agent = a
	if _, err := a.Turn(t.Context(), "first"); err != nil {
		t.Fatal(err)
	}

	c.setInput("/handoff next task")

	for i := range 2 {
		cmd := c.execute(c.editor.Value())
		if cmd == nil {
			t.Fatal("no handoff")
		}

		if i == 1 {
			c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("follow up")})
			c.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
		}

		c.Update(cmd())

		if i == 1 {
			if c.agent.Session() != s || !c.pasting {
				t.Fatal("switched with pending clipboard")
			}

			c.Update(terminal.ClipboardResult{Image: "fixture"})
		}

		if i == 0 && (c.agent.Session() != s || c.editor.Value() != "/handoff next task") {
			t.Fatal("lost original on error")
		}
	}

	if _, err := os.Stat(filepath.Join(home, "unexpected")); !os.IsNotExist(err) {
		t.Fatal("unexpected command")
	}

	if c.agent.Session().Parent != s.ID() || c.agent.Session().HasTurns() || len(s.Messages) != 3 || calls.Load() != 3 || c.agent.Session().Total.Input != 0 || s.Total.Input != 210 || !strings.Contains(c.editor.Value(), "Inspect main.go") {
		t.Fatal(c.View())
	}

	if len(c.images) != 0 || strings.Contains(c.editor.Value(), "follow up") || len(c.recovered) != 1 {
		t.Fatal("mixed draft and brief")
	}

	c.afterDraftSent()

	if c.editor.Value() != "follow up" || len(c.images) != 1 || c.images[0] != "fixture" {
		t.Fatal("lost draft or attachment")
	}

	latest, err := agent.OpenSessionAt(home, ".", true)
	if err != nil {
		t.Fatal(err)
	}
	defer latest.Close()

	if latest.ID() != s.ID() || latest.Total.Input != 210 {
		t.Fatal("draft replaced latest")
	}
}

func TestSideCommandStaysOutOfNextRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Content string }
			Tools    json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 {
			t.Error("invalid request")
			return
		}

		switch body.Messages[len(body.Messages)-1].Content {
		case "side question":
			if len(body.Messages) != 4 || body.Tools != nil {
				t.Error("wrong side context")
			}

			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"temporary answer"},"finish_reason":"stop"}]}`)

			return
		case "continue":
			if len(body.Messages) != 4 || body.Messages[2].Content != "main answer" {
				t.Error("side conversation leaked")
			}
		}

		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"main answer"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	c := testChat(t)

	c.agent = agent.New(agent.Model{ID: "test", NoAuth: true, URL: server.URL}, nil, "")
	if _, err := c.agent.Turn(t.Context(), "first"); err != nil {
		t.Fatal(err)
	}

	c.setInput("/btw side question")

	cmd := c.execute(c.editor.Value())
	if cmd == nil {
		t.Fatal("no side request")
	}

	c.Update(cmd())

	if strings.Contains(c.content, "temporary answer") || !strings.Contains(c.View(), "temporary answer") || c.cancel != nil || len(c.history) > 0 {
		t.Fatal(c.View())
	}

	if _, err := c.agent.Turn(t.Context(), "continue"); err != nil {
		t.Fatal(err)
	}

	c.setInput("/rename Release discussion")
	c.execute(c.editor.Value())

	if c.agent.Session().Title != "Release discussion" {
		t.Fatal(c.View())
	}
}

func TestCompactWithFocus(t *testing.T) {
	home := t.TempDir()

	s, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Content string }
			Tools    json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}

		if calls.Add(1) == 3 && (body.Tools != nil || len(body.Messages) != 4 || !strings.Contains(body.Messages[3].Content, "include tests")) {
			t.Error("unexpected summary request")
		}

		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Saved decisions"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	a, err := s.Start(agent.Model{ID: "test", URL: server.URL, NoAuth: true}, "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	for _, q := range []string{strings.Repeat("older ", 100), "recent"} {
		if _, err = a.Turn(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}

	c := testChat(t)
	c.open(a)
	c.setInput("/compact include tests")

	cmd := c.execute(c.editor.Value())
	if cmd == nil || c.operation != compacting {
		t.Fatal("summary not started")
	}

	for _, work := range cmd().(tea.BatchMsg) {
		c.Update(work())
	}

	if c.cancel != nil || !strings.Contains(c.content, "Context summarized") || a.ContextSummary() != "Saved decisions" {
		t.Fatal(c.content)
	}

	c.contextCommand("summary")
	c.contextCommand("restore")

	if a.ContextSummary() != "" || calls.Load() != 3 {
		t.Fatal("restore", calls.Load())
	}
}

func TestSideQuestionDuringAnswer(t *testing.T) {
	for _, order := range []string{"side first", "main first", "cancel side", "shutdown"} {
		t.Run(order, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())

			mainStarted, sideStarted := make(chan struct{}), make(chan struct{})
			releaseMain, releaseSide := make(chan struct{}), make(chan struct{})

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Tools    json.RawMessage
					Messages []struct{ Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) < 2 {
					t.Error("invalid request", err)
					return
				}

				switch body.Messages[len(body.Messages)-1].Content {
				case "main":
					close(mainStarted)

					select {
					case <-releaseMain:
					case <-r.Context().Done():
						return
					}
				case "question":
					if len(body.Messages) != 3 || body.Messages[1].Content != "main" || body.Tools != nil {
						t.Error("wrong side context")
					}

					close(sideStarted)

					select {
					case <-releaseSide:
					case <-r.Context().Done():
						return
					}

					_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"temporary answer"},"finish_reason":"stop"}]}`)

					return
				case "continue":
					if len(body.Messages) != 4 || body.Messages[2].Content != "main answer" {
						t.Error("side conversation leaked")
					}
				default:
					t.Error("unexpected request")
					return
				}

				_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"main answer"},"finish_reason":"stop"}]}`)
			}))
			defer server.Close()

			c := testChat(t)

			c.agent = agent.New(agent.Model{ID: "test", NoAuth: true, URL: server.URL}, nil, "")
			defer c.finish()

			run := func(cmd tea.Cmd) <-chan tea.Msg {
				t.Helper()

				if cmd == nil {
					t.Fatal("request not started")
				}

				done := make(chan tea.Msg, 1)
				go func() { done <- cmd() }()

				return done
			}
			wait := func(ch <-chan struct{}) {
				t.Helper()

				select {
				case <-ch:
				case <-time.After(3 * time.Second):
					t.Fatal("request did not start")
				}
			}
			main := run(c.runTurn(agent.Input{Text: "main"}))

			wait(mainStarted)
			c.setInput("/btw question")
			side := run(c.key(tea.KeyMsg{Type: tea.KeyEnter}))

			wait(sideStarted)
			c.setInput("/btw another")
			c.submit(c.editor.Value())

			if c.editor.Value() != "/btw another" {
				t.Fatal("lost draft")
			}

			c.setInput("draft")

			if order == "shutdown" {
				c.finish()
				return
			}

			if order == "main first" {
				close(releaseMain)
				c.Update(<-main)

				if c.operation != askingAside {
					t.Fatal("lost pending side question")
				}
			}

			want := 2

			if order == "cancel side" {
				c.key(tea.KeyMsg{Type: tea.KeyEsc})

				want = 1
			} else {
				close(releaseSide)
			}

			c.Update(<-side)

			if order != "main first" {
				if c.operation != answering || c.cancel == nil {
					t.Fatal("side question stopped the main turn")
				}

				close(releaseMain)
				c.Update(<-main)
			}

			if c.lastAnswer != "main answer" || c.cancel != nil || c.editor.Value() != "draft" || c.agent.Stats().Total.Requests != want || c.agent.Usage().Requests != 1 || strings.Contains(c.content, "temporary answer") || strings.Contains(c.View(), "temporary answer") != (want == 2) {
				t.Fatal(c.content, c.agent.Stats().Total.Requests, c.editor.Value())
			}

			if _, err := c.agent.Turn(t.Context(), "continue"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAsidePanel(t *testing.T) {
	c := testChat(t)
	c.cfg.NoColor = true
	c.setInput("draft")
	c.btw.start("Which cluster?")
	c.Update(asideResult{answer: "Test cluster"})
	c.btw.start("What did you run?")
	c.Update(asideResult{answer: "First line\n\n" + strings.Repeat("details\n\n", 25) + "Last line"})
	c.add(strings.Repeat("main response\n", 30))

	key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }
	check := func(want string) {
		t.Helper()

		view := c.View()
		if !strings.Contains(view, want) || strings.Count(view, "\n") != c.height-1 || c.editor.Value() != "draft" {
			t.Fatal(view)
		}
	}
	check("First line")
	check("What did you run?")
	check("main response")

	if strings.Contains(c.content, "First line") || strings.Contains(c.View(), "Last line") {
		t.Fatal("side answer leaked or overflowed")
	}

	key(tea.KeyF4)
	check("/btw · 2/2")
	key(tea.KeyEnd)
	check("Last line")
	key(tea.KeyLeft)
	check("Test cluster")
	key(tea.KeyEsc)

	if strings.Contains(c.View(), "Test cluster") {
		t.Fatal("panel still visible")
	}

	key(tea.KeyF4)
	key(tea.KeyRight)
	c.Update(tea.WindowSizeMsg{Width: 32, Height: 8})
	check("First line")
	key(tea.KeyF4)
	check("/btw")
	c.open(agent.New(agent.Model{ID: "other"}, nil, ""))
	key(tea.KeyF4)

	if len(c.btw.entries) != 0 || c.btw.expanded {
		t.Fatal("side questions carried over to a different chat")
	}
}
