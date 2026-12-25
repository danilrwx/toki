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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danilrwx/toki/internal/diag"
)

func TestRepairArguments(t *testing.T) {
	t.Setenv("TEST_KEY", "fake")

	for _, fail := range []bool{false, true} {
		var count atomic.Int32

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Messages []message `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}

			step := count.Add(1)
			// Two rejected sequences separated by a valid batch each get three corrections.
			if step >= 3 && step != 6 && !strings.Contains(req.Messages[len(req.Messages)-1].Content, "rejected") {
				t.Error("missing correction")
			}

			if step == 9 {
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"done"}}]}`))
				return
			}

			if step != 1 && (step != 5 || fail) {
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"b","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo skipped\"}"}},{"id":"c","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo invalid\",\"timeout\":30}"}}]}}]}`))
				return
			}

			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo ok\"}"}}]}}]}`))
		}))

		var calls []string

		a := New(Model{ID: "test", URL: server.URL, KeyEnv: "TEST_KEY"}, func(e ToolEvent) { calls = append(calls, e.Command) }, "")
		answer, err := a.Turn(t.Context(), "test")

		server.Close()

		stats := a.ContextStats()

		if fail {
			if !errors.Is(err, errArguments) || count.Load() != 5 || len(a.session.Messages) != 5 || a.session.Messages[3].Role != "tool" || strings.Join(calls, ",") != "echo ok" {
				t.Fatal(err, calls)
			}

			if stats.Corrections != 3 || stats.CorrectionHits != 0 {
				t.Fatal(stats.Corrections, stats.CorrectionHits)
			}
		} else if err != nil || count.Load() != 9 || answer != "done" || len(a.session.Messages) != 7 || strings.Join(calls, ",") != "echo ok,echo ok" {
			t.Fatal(err, answer, calls)
		} else if stats.Corrections != 6 || stats.CorrectionHits != 1 {
			t.Fatal(stats.Corrections, stats.CorrectionHits)
		}
	}
}

func TestRejectedCallHistory(t *testing.T) {
	good := delegatedCall("first", `{"task":"private-fixture"}`)
	for _, tc := range []struct {
		name  string
		calls []call
		want  string
	}{
		{"empty task", []call{delegatedCall("a", `{"task":""}`)}, "Invalid agent call"},
		{"disabled", []call{good}, "Agent delegation disabled"},
		{"limit", []call{good, delegatedCall("second", `{"task":"another"}`)}, "Agent turn limit reached"},
		{"MCP", []call{invocationFor("a", "tool_call", `{}`)}, "Invalid MCP call"},
		{"Bash", []call{invocationFor("a", "bash", `{"command":""}`)}, "Invalid Bash arguments"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			a := persistedAgent(t, home)
			d := DefaultDelegation()
			d.Enabled = tc.name != "disabled"
			d.PerTurn = 1
			a.SetDelegation(d)

			requests := 0

			a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
				requests++
				return completion{message: message{Role: "assistant", Calls: tc.calls}}, nil
			})
			if _, err := a.Turn(t.Context(), "test"); err == nil || requests != 4 || len(a.Children().List()) != 0 {
				t.Fatal("expected initial rejection and three corrections without execution", requests, err)
			}

			a.session.Close()

			s, err := OpenSessionAt(home, home, true)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()

			for _, name := range []string{"session.json", "messages.jsonl"} {
				data, err := os.ReadFile(filepath.Join(s.dir, name))
				if err != nil || bytes.Contains(data, []byte("private-fixture")) {
					t.Fatal("could not verify rejected arguments stayed out of", name, err)
				}
			}

			var failure Entry

			for entry := range s.Transcript {
				if entry.Kind == FailureEntry {
					failure = entry
				}
			}

			if failure.Text != tc.want || failure.RanTool {
				t.Fatalf("reopened: %q, ran tool: %t, want %q without execution", failure.Text, failure.RanTool, tc.want)
			}
		})
	}
}

// Both classifiers must pick the same wrapped error, whatever the nesting order.
func TestRejectedCallClassification(t *testing.T) {
	for _, tc := range []struct {
		err     error
		message string
		reason  diag.Reason
	}{
		{fmt.Errorf("%w: %w", errAgentCall, errArguments), "Invalid agent call", diag.RejectedReason},
		{fmt.Errorf("%w: %w", errAgentCall, errRemote), "Invalid agent call", diag.RejectedReason},
		{fmt.Errorf("%w: %w", errArguments, errAgentCall), "Invalid agent call", diag.RejectedReason},
		{fmt.Errorf("%w: %w", errRemote, errArguments), "Invalid MCP call", diag.RemoteReason},
	} {
		if got := safeFailure(tc.err); got != tc.message {
			t.Fatalf("got %q, want %q", got, tc.message)
		}

		if _, reason := diagFailure(tc.err); reason != tc.reason {
			t.Fatalf("got %v, want %v", reason, tc.reason)
		}
	}
}

func TestDelegationLimitRecovery(t *testing.T) {
	for _, retry := range []bool{false, true} {
		t.Run(fmt.Sprintf("reduce=%t", retry), func(t *testing.T) {
			a, _, home := delegationFixture(t, func(w http.ResponseWriter, _ *http.Request) {
				childReply(w, "result")
			})

			var first, second []call
			for i := range 5 {
				first = append(first, delegatedCall(fmt.Sprintf("a%d", i), `{"task":"analyze"}`))
				second = append(second, delegatedCall(fmt.Sprintf("b%d", i), `{"task":"review"}`))
			}

			mixed := append([]call{invocationFor("shell", "bash", `{"command":"touch unexpected"}`)}, second...)
			step := 0
			a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
				step++
				canDelegate := false

				for _, tool := range r.tools {
					if tool.Name == "agent" {
						canDelegate = true
					}
				}

				m := message{Role: "assistant"}

				switch {
				case step == 1:
					m.Calls = first
				case step == 2:
					m.Calls = mixed
				case !canDelegate:
					m.Content = "done"
				case retry:
					m.Calls = second[:1]
				default:
					m.Calls = mixed
				}

				if !canDelegate && !retry {
					text := r.history[len(r.history)-1].Content
					if step != 2+maxRepairs || !strings.Contains(text, "Continue without agents") || r.mode != withTools {
						t.Errorf("unexpected fallback at step %d: %s", step, text)
					}
				}

				if step == 3 {
					text := r.history[len(r.history)-1].Content
					if !strings.Contains(text, "requested: 5") || !strings.Contains(text, "remaining: 1") {
						t.Errorf("missing delegation counts: %s", text)
					}
				}

				return completion{message: m}, nil
			})

			answer, err := a.Turn(t.Context(), "two rounds")

			want := 5
			if retry {
				want++
			}

			if err != nil || answer != "done" || len(a.Children().List()) != want {
				t.Fatal(answer, err, len(a.Children().List()))
			}

			if _, err := os.Stat(filepath.Join(home, "unexpected")); !os.IsNotExist(err) {
				t.Fatal("ran part of the rejected batch", err)
			}

			a.backend = oneBatch(delegatedCall("next", `{"task":"next turn"}`))
			if _, err := a.Turn(t.Context(), "continue"); err != nil || len(a.Children().List()) != want+1 {
				t.Fatal("delegation did not reset", err)
			}
		})
	}
}
