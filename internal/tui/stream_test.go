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
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
)

func TestStreamPreviewIsTransient(t *testing.T) {
	c := testChat(t)
	_ = c.send("start")
	n := len(c.thread)
	c.stream.append("hello **preview")
	c.Update(tick{})

	if !strings.Contains(c.content, "preview") || len(c.thread) != n || c.lastAnswer != "" {
		t.Fatal(c.content)
	}

	c.stream.append("**\n\n" + strings.Repeat("row\n\n", 50))
	c.Update(tick{})
	c.view.SetYOffset(1)
	c.stream.append("tail")
	c.Update(tick{})

	if c.view.YOffset != 1 || !strings.Contains(c.content, "tail") {
		t.Fatal("lost scroll position or delta")
	}

	c.Update(result{err: context.Canceled})

	if strings.Contains(c.content, "preview") || c.lastAnswer != "" || c.stream != nil {
		t.Fatal(c.content)
	}
}

func TestStreamPreviewWrapsToViewport(t *testing.T) {
	c := testChat(t)
	c.view.Width = 20
	c.preview = "Привет **мир** " + strings.Repeat("длинный текст ", 8)
	c.reflow()

	for _, line := range strings.Split(c.content, "\n") {
		if ansi.StringWidth(line) > c.view.Width {
			t.Fatalf("line exceeds viewport: %q", line)
		}
	}

	if !strings.Contains(c.content, "\n  ") {
		t.Fatalf("preview did not wrap: %q", c.content)
	}
}

func TestStreamCommentarySurvivesToolsAndResume(t *testing.T) {
	home := t.TempDir()

	var requests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)

		w.Header().Set("Content-Type", "text/event-stream")

		if requests.Add(1) == 1 {
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"role":"assistant","content":"Checking files"}}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\"pwd\"}"}},{"index":1,"id":"b","type":"function","function":{"name":"bash","arguments":"{\"command\":\"true\"}"}}]},"finish_reason":"tool_calls"}]}
data: [DONE]
`)

			return
		}

		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"role":"assistant","content":"All done"},"finish_reason":"stop"}]}
data: [DONE]
`)
	}))
	defer server.Close()

	c := testChat(t)

	s, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	model := agent.Model{ID: "test", URL: server.URL, NoAuth: true}

	a, err := s.Start(model, "main", func(e agent.ToolEvent) { c.Update(e) }, "")
	if err != nil {
		t.Fatal(err)
	}

	c.open(a)
	c.onToolFinished = func(done agent.ToolFinished) { c.Update(done) }
	cmd := c.runTurn(agent.Input{Text: "check"})
	c.Update(cmd())

	check := func() {
		t.Helper()

		before, after, ok := strings.Cut(ansi.Strip(c.content), "✓ Bash  ×2")
		if !ok || strings.Count(before, "Checking files") != 1 || strings.Contains(after, "Checking files") || strings.Count(after, "All done") != 1 || c.lastAnswer != "All done" {
			t.Fatal(c.content)
		}
	}
	check()
	s.Close()

	next, err := s.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()

	resumed, err := next.Start(model, "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	c.open(resumed)
	check()
	c.resumeRecap(time.Now().Add(time.Hour))

	if !strings.Contains(c.content, "Recap · ") || !strings.Contains(c.content, "2 tool calls") || requests.Load() != 2 {
		t.Fatal(c.content)
	}
}
