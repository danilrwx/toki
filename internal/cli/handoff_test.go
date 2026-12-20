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

package cli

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

	"github.com/danilrwx/toki/internal/agent"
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

	s, err := agent.OpenSession(home, false)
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

		c.Update(cmd())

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

	latest, err := agent.OpenSession(home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer latest.Close()

	if latest.ID() != s.ID() || latest.Total.Input != 210 {
		t.Fatal("draft replaced latest")
	}
}
