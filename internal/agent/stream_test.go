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
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPreviewBeforeCompletion(t *testing.T) {
	for _, tc := range []struct {
		name        string
		p           provider
		first, last string
	}{
		{"responses", provider{Responses: true}, `data: {"type":"response.output_text.delta","delta":"Hi"}`, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hi!"}]}],"usage":{"input_tokens":8,"output_tokens":2}}}`},
		{"chat", provider{}, `data: {"choices":[{"delta":{"role":"assistant","content":"Hi"}}]}`, `data: {"choices":[{"delta":{"content":"!"},"finish_reason":"stop"}]}

data: {"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":2}}

data: [DONE]`},
		{"messages", provider{Anthropic: true}, `data: {"type":"message_start","message":{"role":"assistant","usage":{"input_tokens":5,"cache_read_input_tokens":3,"output_tokens":1}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hi"}}`, `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"!"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}

data: {"type":"message_stop"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := make(chan struct{})

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Stream  bool
					Options struct {
						Usage bool `json:"include_usage"`
					} `json:"stream_options"`
				}
				if json.NewDecoder(r.Body).Decode(&req) != nil || !req.Stream || req.Options.Usage != (!tc.p.Anthropic && !tc.p.Responses) {
					t.Error("unexpected streaming options")
				}

				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				fmt.Fprintf(w, "%s\n\n", tc.first)
				w.(http.Flusher).Flush()

				select {
				case <-seen:
				case <-time.After(3 * time.Second):
					t.Error("preview blocked until completion")
				}

				fmt.Fprintf(w, "%s\n\n", tc.last)
			}))
			defer server.Close()

			p := tc.p
			p.URL, p.NoAuth = server.URL, true
			h := httpModel{provider: p, client: server.Client()}

			var preview string

			got, err := h.Complete(t.Context(), modelRequest{preview: func(text string) {
				preview += text
				if preview == "Hi" {
					close(seen)
				}
			}})
			if err != nil || got.Content != "Hi!" || got.promptTokens != 8 || got.completionTokens != 2 || !got.measured {
				t.Fatalf("reply: %+v, %v", got, err)
			}
		})
	}
}

func TestChatStreamUsageWithEmptyChoiceAfterFinish(t *testing.T) {
	const reply = `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"Hi!"}}]}

data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

`

	const usage = `data: {"choices":[{"index":0,"delta":{ },"finish_reason":null}],"usage":{"prompt_tokens":8,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":3}}}

`

	const done = "data: [DONE]\n\n"

	for _, tc := range []struct {
		name, tail string
		ok         bool
	}{
		{"usage before done", usage + done, true},
		{"missing done", usage, false},
		{"missing usage", strings.Replace(usage, `"usage":{`, `"ignored":{`, 1) + done, false},
		{"new content", strings.Replace(usage, "{ }", `{"content":"unexpected"}`, 1) + done, false},
		{"new tool call", strings.Replace(usage, "{ }", `{"tool_calls":[{"index":0,"id":"late"}]}`, 1) + done, false},
		{"second finish", strings.Replace(usage, `"finish_reason":null`, `"finish_reason":"stop"`, 1) + done, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var preview string

			got, err := streamMessages(strings.NewReader(reply+tc.tail), false, true, func(text string) { preview += text })
			if tc.ok {
				if err != nil || got.Content != "Hi!" || !got.measured || got.promptTokens != 8 || got.completionTokens != 2 || got.cached == nil || *got.cached != 3 {
					t.Fatalf("reply: %+v, %v", got, err)
				}
			} else if !errors.Is(err, errStream) || got.Content != "" || len(got.Calls) != 0 {
				t.Fatalf("unexpected reply: %+v, %v", got, err)
			}

			if preview != "Hi!" {
				t.Fatalf("preview: %q", preview)
			}
		})
	}
}

func TestStreamToolCommit(t *testing.T) {
	for _, tc := range []struct {
		name         string
		anthropic    bool
		partial, end string
	}{
		{"chat", false, `data: {"choices":[{"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":"}}]}}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"pwd\"}"}}]},"finish_reason":"tool_calls"}]}
data: {"choices":[],"usage":{"prompt_tokens":4,"completion_tokens":2}}
`, `data: [DONE]`},
		{"messages", true, `data: {"type":"message_start","message":{"role":"assistant","usage":{"input_tokens":4}}}
data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"a","name":"bash","input":{}}}
data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"command\":"}}
data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"\"pwd\"}"}}
data: {"type":"content_block_stop","index":0}
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":2}}
`, `data: {"type":"message_stop"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			preview := func(string) { t.Error("tool arguments leaked into text") }
			for _, tail := range []string{"", "data: {", tc.end} {
				got, err := streamMessages(strings.NewReader(tc.partial+tail), tc.anthropic, true, preview)
				if !got.measured || got.promptTokens != 4 || got.completionTokens != 2 {
					t.Fatalf("lost usage: %+v", got)
				}

				if tail != tc.end {
					if err == nil || len(got.Calls) != 0 {
						t.Fatal("incomplete stream accepted")
					}

					continue
				}

				if err != nil || len(got.Calls) != 1 || got.Calls[0].ID != "a" || got.Calls[0].Function.Arguments != `{"command":"pwd"}` {
					t.Fatalf("tool: %+v, %v", got, err)
				}
			}
		})
	}
}

func TestStreamTurnCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)

		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"type":"message_start","message":{"role":"assistant","usage":{"input_tokens":15,"output_tokens":1}}}`)
		fmt.Fprintln(w, `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"partial"}}`)
		w.(http.Flusher).Flush()

		select {
		case <-r.Context().Done():
		case <-ctx.Done():
		}
	}))
	defer server.Close()

	a := New(Model{ID: "test", Anthropic: true, NoAuth: true, URL: server.URL}, nil, "")

	var events []string

	answer, err := a.StreamTurn(ctx, Input{Text: "question"}, nil, func(text string) {
		events = append(events, text)
		if text != "" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || answer != "" || len(events) != 2 || events[0] != "partial" || events[1] != "" {
		t.Fatalf("events %q, answer %q, error %v", events, answer, err)
	}

	for _, msg := range a.Session().Messages {
		if strings.Contains(msg.Content, "partial") || len(msg.Calls) > 0 {
			t.Fatal("partial answer entered the session")
		}
	}

	if got := a.Stats().Turn; got.Input != 15 || got.Output != 1 {
		t.Fatalf("lost usage: %+v", got)
	}
}

// A buffered response can reach EOF without the HTTP body returning ctx.Err().
func TestStreamCanceledBeforeEOF(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	h := newHTTPModel(provider{URL: "http://127.0.0.1", NoAuth: true}, "")
	h.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		_ = r.Body.Close()

		const partial = `data: {"choices":[{"delta":{"role":"assistant","content":"partial"}}]}`

		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(partial + "\n\n"))}, nil
	})

	_, err := h.Complete(ctx, modelRequest{preview: func(string) { cancel() }})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestModelResponsesBeyondEightMiB(t *testing.T) {
	big := strings.Repeat("y", 8<<20+1024)

	wire := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", big)

	got, err := streamMessages(strings.NewReader(wire), false, true, nil)
	if err != nil || got.Content != big {
		t.Fatalf("large stream rejected: %v, %d bytes", err, len(got.Content))
	}

	single := fmt.Sprintf("data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":%q}]}]}}\n\n", big)
	if got, err := new(Limits).streamResponses(strings.NewReader(single), true, nil); err != nil || got.Content != big {
		t.Fatalf("large Responses event rejected: %v, %d bytes", err, len(got.Content))
	}

	raw := fmt.Sprintf(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":%q}}]}`, big)
	if got, err := decodeHTTP(strings.NewReader(raw), provider{}, true, new(Limits), nil, false); err != nil || got.Content != big {
		t.Fatalf("large JSON response rejected: %v, %d bytes", err, len(got.Content))
	}
}
