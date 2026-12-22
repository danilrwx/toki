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

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSteering(t *testing.T) {
	t.Setenv("TEST_KEY", "fake")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}

		m := req.Messages
		if len(m) == 2 {
			_, _ = w.Write([]byte(`{"usage":{"prompt_tokens":12,"completion_tokens":4},"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo first\"}"}},{"id":"b","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo second\"}"}}]}}]}`))
			return
		}

		if len(m) != 7 || m[3].CallID != "a" || !strings.Contains(m[3].Content, "first") || m[4].CallID != "b" || !strings.Contains(m[4].Content, "Skipped") || m[5].Role != "user" || m[5].Content != "stop after this" || m[6].Content != "report only" {
			t.Errorf("unexpected messages: %+v", m)
		}

		_, _ = w.Write([]byte(`{"usage":{"prompt_tokens":12,"completion_tokens":4},"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"done"}}]}`))
	}))
	defer server.Close()

	var (
		queue []Input
		calls []string
	)

	a := New(Model{ID: "test", URL: server.URL, KeyEnv: "TEST_KEY"}, func(e ToolEvent) {
		calls = append(calls, e.Command)

		queue = append(queue, Input{Text: "stop after this"}, Input{Text: "report only"})
	}, "")

	answer, err := a.StreamTurn(t.Context(), Input{Text: "check"}, func() []Input {
		items := queue
		queue = nil

		return items
	}, nil)
	if a.Usage() != (Usage{Requests: 2, Input: 24, Output: 8, Complete: true}) {
		t.Fatal(a.Usage())
	}

	if err != nil || answer != "done" || len(calls) != 1 || calls[0] != "echo first" {
		t.Fatal(answer, err, calls)
	}
}

func TestLastRequestReportsProgress(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []message
			Tools    []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}

		if len(req.Tools) > 0 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\":\"}"}}]}}]}`))
			return
		}

		if !strings.Contains(req.Messages[len(req.Messages)-1].Content, "Last request") {
			t.Error("missing progress instruction")
		}

		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"partial"}}]}`))
	}))
	defer server.Close()

	for _, limit := range []int{24, 128} {
		calls := 0

		a := New(Model{ID: "test", URL: server.URL, NoAuth: true}, func(ToolEvent) { calls++ }, "")

		var (
			answer string
			err    error
		)
		if limit == 128 {
			answer, err = a.StreamTurn(t.Context(), Input{Text: "check"}, nil, nil)
		} else {
			answer, err = a.Turn(t.Context(), "check")
		}

		if err != nil || answer != "partial" || a.Usage().Requests != limit || calls != limit-1 || len(a.session.Messages) != 2*limit+1 {
			t.Fatal(limit, err, answer, a.Usage())
		}
	}
}

func TestUnlimitedTurn(t *testing.T) {
	a := persistedAgent(t, t.TempDir())

	zero := 0
	a.Configure(Settings{Limits: TurnLimits{Interactive: &zero, Print: &zero}})
	a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) { return shellOutput{Text: "ok"}, nil })

	requests := 0
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		requests++
		if requests == 131 {
			return completion{message: message{Role: "assistant", Content: "finished"}}, nil
		}

		return completion{message: message{Role: "assistant", Calls: []call{invocationFor(fmt.Sprintf("id-%d", requests), "bash", `{"command":"true"}`)}}}, nil
	})

	answer, err := a.StreamTurn(t.Context(), Input{Text: "task"}, nil, nil)
	if err != nil || answer != "finished" || requests != 131 {
		t.Fatal(answer, err, requests)
	}
}
