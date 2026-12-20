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
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAnthropicMessages(t *testing.T) {
	t.Setenv("ANTHROPIC_FIXTURE_KEY", "fixture")

	var requests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "fixture" || r.Header.Get("anthropic-version") != AnthropicVersion || r.Header.Get("Authorization") != "" {
			t.Error("invalid native protocol headers")
		}

		raw, _ := io.ReadAll(r.Body)

		var body struct {
			Model, System string
			Max           int `json:"max_tokens"`
			Messages      []anthropicMessage
			Tools         []map[string]any
		}
		if err := json.Unmarshal(raw, &body); err != nil || body.Model != "test" || body.Max != 2048 || len(body.Tools) != 1 || body.Tools[0]["input_schema"] == nil || !strings.Contains(body.System, "fixture policy") || bytes.Contains(raw, []byte("old reasoning")) {
			t.Error("invalid Anthropic request or replay", err)
		}

		switch requests.Add(1) {
		case 1:
			if !bytes.Contains(raw, []byte(`"type":"image"`)) || !bytes.Contains(raw, []byte(`"type":"tool_result"`)) {
				t.Error("missing portable history or image")
			}

			_, _ = io.WriteString(w, `{"role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","id":"toolu_a","name":"bash","input":{"command":"test"}}],"usage":{"input_tokens":50,"output_tokens":8,"cache_read_input_tokens":200,"cache_creation_input_tokens":40}}`)
		case 2:
			if last := body.Messages[len(body.Messages)-1]; last.Role != "user" || len(last.Content) != 1 || last.Content[0]["tool_use_id"] != "toolu_a" || last.Content[0]["content"] != "exit 0\nok" {
				t.Error("wrong native tool pairing")
			}

			_, _ = io.WriteString(w, `{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"done"}],"usage":{"input_tokens":10,"output_tokens":2,"cache_read_input_tokens":230}}`)
		default:
			t.Error("extra model request")
		}
	}))
	defer server.Close()

	a := New(Model{ID: "before"}, nil, "fixture policy")
	prev := invocationFor("old-id", "bash", `{"command":"previous"}`)
	a.session.Messages = append(a.session.Messages, message{Role: "user", Content: "before"}, message{Role: "assistant", Calls: []call{prev}, Items: []json.RawMessage{json.RawMessage(`{"type":"reasoning","encrypted_content":"old reasoning"}`)}}, message{Role: "tool", CallID: prev.ID, Content: "previous result"}, message{Role: "assistant", Content: "previous answer"})

	model := Model{ID: "test", Anthropic: true, Provider: "fixture", URL: server.URL + "/v1/messages", KeyEnv: "ANTHROPIC_FIXTURE_KEY", MaxOutputTokens: 2048, Prices: &Prices{Input: 2, Output: 4, Cached: new(0.1), CacheWrite: new(3.0)}}
	if err := a.ApproveConnection("fixture/test", model); err != nil {
		t.Fatal(err)
	}

	shellCalls := 0
	a.shell = shellFunc(func(_ context.Context, cmd string, _ []string) (shellOutput, error) {
		shellCalls++

		if cmd != "test" {
			t.Fatal("replayed command")
		}

		return shellOutput{Text: "ok"}, nil
	})

	answer, err := a.StreamTurn(t.Context(), Input{Text: "go", Images: []string{"data:image/png;base64,QQ=="}}, nil, nil)
	if err != nil || answer != "done" || shellCalls != 1 || requests.Load() != 2 {
		t.Fatal(err, answer, shellCalls, requests.Load())
	}

	if u := a.Usage(); u.Input != 530 || u.Cached != 430 || u.CacheWrite != 40 || u.Output != 10 || !u.CostKnown || math.Abs(u.Cost-.000323) > 1e-10 {
		t.Fatal(u)
	}
}

func TestAnthropicIncompleteDoesNotExecute(t *testing.T) {
	reply, err := parseAnthropic([]byte(`{"role":"assistant","stop_reason":"max_tokens","content":[{"type":"tool_use","id":"a","name":"bash","input":{"command":"false"}}],"usage":{"input_tokens":100,"output_tokens":15}}`), true)
	if err == nil || len(reply.Calls) > 0 || !reply.measured {
		t.Fatal(err, reply)
	}

	reply, err = rejectedHTTP(&http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error":{"type":"invalid_request_error","message":"prompt is too long: private data"}}`))}, nil, true)
	if !errors.Is(err, errContextFull) || strings.Contains(err.Error(), "private data") || len(reply.Calls) > 0 {
		t.Fatal(err)
	}

	reply, err = parseAnthropic([]byte(`{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":10,"output_tokens":2,"cache_creation_input_tokens":25}}`), true)
	if err != nil || measure(reply, &Prices{Input: 2, Output: 10}).CostKnown {
		t.Fatal("guessed cache write pricing", err)
	}
}

func TestAnthropicRejectedUsageMatchesSuccessfulUsage(t *testing.T) {
	raw := `{"error":{"type":"invalid_request_error"},"usage":{"input_tokens":10,"output_tokens":3,"cache_read_input_tokens":80,"cache_creation_input_tokens":20}}`
	res := &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(raw))}
	reply, err := rejectedHTTP(res, nil, true)

	u := measure(reply, nil)
	if err == nil || u.Input != 110 || u.Cached != 80 || u.CacheWrite != 20 || u.Output != 3 || !u.Complete || !u.CacheKnown {
		t.Fatal(u, err)
	}
}
