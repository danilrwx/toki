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
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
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
