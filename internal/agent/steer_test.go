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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type steerLog struct {
	queue Steering
	strings.Builder
}

func (l *steerLog) Write(p []byte) (int, error) {
	if l.Len() == 0 {
		l.queue.Push("stop after this")

		l.queue.Push("report only")
	}

	return l.Builder.Write(p)
}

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

	log := &steerLog{}
	a := New(Model{ID: "test", URL: server.URL, KeyEnv: "TEST_KEY"}, log, "")

	answer, err := a.TurnWithSteering(t.Context(), "check", &log.queue)
	if a.Usage() != (Usage{Requests: 2, Input: 24, Output: 8, Complete: true}) {
		t.Fatal(a.Usage())
	}

	if err != nil || answer != "done" || log.String() != "$ \"echo first\"\n" {
		t.Fatal(answer, err, log.String())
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
		var log strings.Builder

		a := New(Model{ID: "test", URL: server.URL, NoAuth: true}, &log, "")

		var (
			answer string
			err    error
		)
		if limit == 128 {
			answer, err = a.TurnWithSteering(t.Context(), "check", &Steering{})
		} else {
			answer, err = a.Turn(t.Context(), "check")
		}

		if err != nil || answer != "partial" || a.Usage().Requests != limit || strings.Count(log.String(), "$ ") != limit-1 || len(a.session.Messages) != 2*limit+1 {
			t.Fatal(limit, err, answer, a.Usage())
		}
	}
}
