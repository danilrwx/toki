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
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestBackoff(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		body, retry string
		attempts    int
		wait        time.Duration
	}{
		{"gateway", 502, "", "", 3, 3 * time.Second},
		{"timeout", 504, "", "", 3, 3 * time.Second},
		{"date", 503, "", "", 3, 6 * time.Second},
		{"rate", 429, "", "4", 3, 8 * time.Second},
		{"too long", 429, "", "31", 1, 0},
		{"quota", 429, `{"error":{"code":"insufficient_quota"}}`, "", 1, 0},
		{"zero input", 503, `{"usage":{"prompt_tokens":0}}`, "", 1, 0},
		{"zero output", 503, `{"usage":{"output_tokens":0}}`, "", 1, 0},
		{"billed", 503, `{"usage":{"input_tokens":128}}`, "", 1, 0},
		{"bad", 400, "", "", 1, 0},
		{"broken response", 200, "{", "", 1, 0},
		{"cancel", 503, "", "", 1, time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHTTPModel(provider{URL: "http://127.0.0.1", NoAuth: true}, "")
				count := 0

				var original []byte

				start := time.Now()

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				h.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
					count++
					data, err := io.ReadAll(r.Body)
					_ = r.Body.Close()

					if err != nil || len(data) == 0 || count > 1 && !bytes.Equal(data, original) {
						t.Fatal("request changed")
					}

					original = data
					header := http.Header{}
					header.Set("Retry-After", tc.retry)

					if tc.name == "date" {
						header.Set("Retry-After", start.Add(4*time.Second).UTC().Format(http.TimeFormat))
					}

					if tc.name == "cancel" {
						time.AfterFunc(time.Millisecond, cancel)
					}

					return &http.Response{StatusCode: tc.status, Header: header, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
				})

				var waits []RetryWait

				reply, err := h.Complete(ctx, modelRequest{onRetry: func(w RetryWait) { waits = append(waits, w) }, history: []message{{Role: "user", Content: "test"}}})

				if tc.name != "cancel" && len(waits) != tc.attempts-1 {
					t.Fatal(waits)
				}

				if tc.name == "rate" && (waits[0].Attempt != 2 || waits[0].Status != 429 || waits[0].Until.Sub(start) != 4*time.Second) {
					t.Fatal(waits)
				}

				if err == nil || count != tc.attempts || time.Since(start) != tc.wait || tc.name == "cancel" && !errors.Is(err, context.Canceled) || tc.name == "billed" && reply.promptTokens != 128 {
					t.Fatal(count, time.Since(start), err)
				}
			})
		})
	}
}

func TestBackoffAfterBash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := New(Model{ID: "test", URL: "http://127.0.0.1", NoAuth: true}, nil, "")
		runs, calls := 0, 0
		a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) {
			runs++
			return shellOutput{Text: "observed"}, nil
		})
		a.backend.(*httpModel).client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			_ = req.Body.Close()
			status := 200
			body := `{"choices":[{"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`

			switch calls {
			case 1:
				body = `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\"pwd\"}"}}]},"finish_reason":"tool_calls"}]}`
			case 2:
				status = 503
				body = "busy"
			}

			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
		})

		text, err := a.Turn(t.Context(), "test")
		if err != nil || text != "done" || calls != 3 || runs != 1 {
			t.Fatal(err, calls, runs)
		}
	})
}

func TestTransportBackoff(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
		want    int
		cancel  bool
	}{
		{"unexpected EOF", io.ErrUnexpectedEOF, 3, false},
		{"EOF", io.EOF, 3, false},
		{"other", errors.New("bad request"), 1, false},
		{"cancel", io.ErrUnexpectedEOF, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHTTPModel(provider{URL: "http://127.0.0.1", NoAuth: true}, "")

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				count := 0

				var first []byte

				h.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
					count++
					b, err := io.ReadAll(r.Body)
					_ = r.Body.Close()

					if err != nil {
						t.Fatal(err)
					}

					if count == 1 {
						first = b
					} else if !bytes.Equal(first, b) {
						t.Fatal("request changed")
					}

					return nil, tc.failure
				})

				var waits []RetryWait

				_, err := h.Complete(ctx, modelRequest{history: []message{{Role: "user", Content: "test"}}, onRetry: func(w RetryWait) {
					waits = append(waits, w)

					if tc.cancel {
						cancel()
					}
				}})
				if count != tc.want || err == nil || tc.cancel && !errors.Is(err, context.Canceled) {
					t.Fatal(count, err)
				}

				if tc.want == 3 && (len(waits) != 2 || waits[0].Status != 0 || waits[0].Attempt != 2) {
					t.Fatal(waits)
				}
			})
		})
	}
}

func TestTransportBackoffAfterBash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := New(Model{ID: "test", URL: "http://127.0.0.1", NoAuth: true}, nil, "")
		runs, calls := 0, 0
		a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) {
			runs++
			return shellOutput{Text: "observed"}, nil
		})
		a.backend.(*httpModel).client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			_ = req.Body.Close()

			if calls == 2 {
				return nil, io.ErrUnexpectedEOF
			}

			body := `{"choices":[{"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`
			if calls == 1 {
				body = `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\"pwd\"}"}}]},"finish_reason":"tool_calls"}]}`
			}

			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})

		text, err := a.Turn(t.Context(), "test")
		if err != nil || text != "done" || calls != 3 || runs != 1 {
			t.Fatal(text, err, calls, runs)
		}
	})
}

func TestStreamRetryProtocols(t *testing.T) {
	for _, tc := range []struct {
		name              string
		model             Model
		partial, complete string
		input, output     int
	}{
		{name: "responses", model: Model{Responses: true}, partial: `data: {"type":"response.output_text.delta","delta":"old"}

data: {"type":"response.output_item.done","item":{"type":"function_call","name":"bash","call_id":"bad","arguments":"{\"command\":\"bad\"}"}}

`, complete: `data: {"type":"response.output_text.delta","delta":"new"}

data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"new"}]}],"usage":{"input_tokens":8,"output_tokens":2}}}

`, input: 8, output: 2},
		{name: "anthropic", model: Model{Anthropic: true}, partial: `data: {"type":"message_start","message":{"role":"assistant","usage":{"input_tokens":5,"cache_read_input_tokens":3}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"old"}}

`, complete: `data: {"type":"message_start","message":{"role":"assistant","usage":{"input_tokens":5,"cache_read_input_tokens":3}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"new"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}

data: {"type":"message_stop"}

`, input: 16, output: 2},
		{name: "chat", partial: `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"old"}}]}

`, complete: `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"new"},"finish_reason":"stop"}]}

data: {"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":2}}

data: [DONE]

`, input: 8, output: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tc.model.ID = "test"
				tc.model.URL = "http://127.0.0.1"
				tc.model.NoAuth = true
				a := New(tc.model, nil, "")
				calls, runs := 0, 0
				a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) { runs++; return shellOutput{}, nil })
				a.backend.(*httpModel).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					_ = r.Body.Close()

					body := tc.complete
					if calls == 1 {
						body = tc.partial
					}

					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				})

				var (
					preview string
					events  []string
				)

				result, err := a.StreamTurn(t.Context(), Input{Text: "test"}, nil, func(text string) {
					events = append(events, text)
					if text == "" {
						preview = ""
					} else {
						preview += text
					}
				})

				u := a.Usage()
				if err != nil || result != "new" || calls != 2 || runs != 0 || u.Requests != 2 || u.Complete || u.Input != tc.input || u.Output != tc.output {
					t.Fatal(result, err, calls, runs, u, events)
				}

				if !slices.Contains(events, "old") || !slices.Contains(events, "new") || preview != "" {
					t.Fatal(events, preview)
				}
			})
		})
	}
}

func TestStreamRetryTerminalAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name, wire string
		cancel     bool
		attempts   int
	}{
		{name: "invalid prompt", wire: `data: {"type":"response.failed","response":{"error":{"code":"invalid_prompt"}}}`, attempts: 1},
		{name: "malformed", wire: `data: {`, attempts: 1},
		{name: "cancel", wire: `data: {"type":"response.created"}`, cancel: true, attempts: 1},
		{name: "exhaust", wire: `data: {"type":"response.created"}`, attempts: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := New(Model{ID: "test", URL: "http://127.0.0.1", NoAuth: true, Responses: true}, nil, "")

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				calls := 0
				a.backend.(*httpModel).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					_ = r.Body.Close()

					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.wire))}, nil
				})
				a.OnRetry(func(RetryWait) {
					if tc.cancel {
						cancel()
					}
				})

				_, err := a.Turn(ctx, "test")
				if err == nil || calls != tc.attempts || tc.cancel && !errors.Is(err, context.Canceled) {
					t.Fatal(err, calls)
				}

				if tc.name == "exhaust" || tc.cancel {
					u := a.Usage()
					if u.Requests != tc.attempts || u.Complete {
						t.Fatal(u)
					}
				}
			})
		})
	}
}

func TestStreamRetryAfterBash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := New(Model{ID: "test", URL: "http://127.0.0.1", NoAuth: true}, nil, "")
		runs, calls := 0, 0
		a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) {
			runs++
			return shellOutput{Text: "observed"}, nil
		})
		a.backend.(*httpModel).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			data, _ := io.ReadAll(r.Body)
			_ = r.Body.Close()

			if calls > 1 && !strings.Contains(string(data), "observed") {
				t.Error("missing recorded tool result")
			}

			body := `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}

data: {"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":2}}

data: [DONE]

`

			switch calls {
			case 1:
				body = `data: {"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\"pwd\"}"}}]},"finish_reason":"tool_calls"}]}

data: {"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":2}}

data: [DONE]

`
			case 2:
				body = `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"partial"}}]}`
			}

			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		text, err := a.Turn(t.Context(), "test")

		u := a.Usage()
		if err != nil || text != "done" || runs != 1 || calls != 3 || u.Requests != 3 || u.Complete {
			t.Fatal(text, err, runs, calls, u)
		}
	})
}

func TestStreamRetrySideUsage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := New(Model{ID: "test", URL: "http://127.0.0.1", NoAuth: true, Responses: true}, nil, "")
		calls := 0
		a.backend.(*httpModel).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			_ = r.Body.Close()

			body := `data: {"type":"response.created"}`
			if calls == 2 {
				body = `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":8,"output_tokens":2}}}`
			}

			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})

		text, u, err := a.sideHistory(t.Context(), []message{{Role: "user", Content: "test"}}, "", textOnly)
		if err != nil || text != "ok" || calls != 2 || u.Requests != 2 || u.Complete || u.Input != 8 || u.Output != 2 {
			t.Fatal(text, u, err, calls)
		}
	})
}

type brokenStream struct{ data *strings.Reader }

func (r brokenStream) Read(p []byte) (int, error) {
	if r.data.Len() > 0 {
		return r.data.Read(p)
	}

	return 0, io.ErrUnexpectedEOF
}
func (brokenStream) Close() error { return nil }

func TestStreamRetryReadError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHTTPModel(provider{URL: "http://127.0.0.1", NoAuth: true, Responses: true}, "")
		calls := 0
		h.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			_ = r.Body.Close()

			var body io.ReadCloser = brokenStream{strings.NewReader("data: {\"type\":\"response.created\"}\n\n")}
			if calls == 2 {
				body = io.NopCloser(strings.NewReader(`data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}}`))
			}

			return &http.Response{StatusCode: 200, Body: body}, nil
		})

		reply, err := h.Complete(t.Context(), modelRequest{history: []message{{Role: "user", Content: "test"}}})
		if err != nil || calls != 2 || reply.Content != "ok" || len(reply.prior) != 1 {
			t.Fatal(reply, err, calls)
		}
	})
}

type expiredFixture struct {
	refreshes int
	err       error
}

func (f *expiredFixture) Token(context.Context) (string, error) { return "old", nil }
func (f *expiredFixture) RefreshRejected(ctx context.Context, rejected string) (string, error) {
	f.refreshes++

	if rejected != "old" {
		return "", errors.New("wrong rejected token")
	}

	if f.err != nil {
		return "", f.err
	}

	return "new", ctx.Err()
}

func TestExpiredChatGPTTokenRetry(t *testing.T) {
	for _, tc := range []struct {
		name, body                           string
		chatGPT, billed, repeat, failRefresh bool
		mode                                 requestMode
		wantCalls, wantRefresh               int
	}{
		{name: "expired", body: `{"error":{"code":"token_expired"}}`, chatGPT: true, wantCalls: 2, wantRefresh: 1},
		{name: "repeated", body: `{"error":{"code":"token_expired"}}`, chatGPT: true, repeat: true, wantCalls: 2, wantRefresh: 1},
		{name: "refresh fails", body: `{"error":{"code":"token_expired"}}`, chatGPT: true, failRefresh: true, wantCalls: 1, wantRefresh: 1},
		{name: "billed", body: `{"error":{"code":"token_expired"},"usage":{"input_tokens":4}}`, chatGPT: true, wantCalls: 1},
		{name: "other auth", body: `{"error":{"code":"invalid_api_key"}}`, chatGPT: true, wantCalls: 1},
		{name: "api key", body: `{"error":{"code":"token_expired"}}`, wantCalls: 1},
		{name: "keepalive", body: `{"error":{"code":"token_expired"}}`, chatGPT: true, mode: cacheRefresh, wantCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := &expiredFixture{}
			if tc.failRefresh {
				src.err = errors.New("refresh failed")
			}

			h := &httpModel{provider: provider{ChatGPT: tc.chatGPT}, auth: src, client: &http.Client{}}
			calls := 0
			h.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				data, _ := io.ReadAll(r.Body)
				_ = r.Body.Close()

				if string(data) != `{"input":"fixture"}` {
					t.Error("request changed")
				}

				want := "Bearer old"
				if calls == 2 {
					want = "Bearer new"
				}

				if r.Header.Get("Authorization") != want {
					t.Error("wrong authorization")
				}

				status, body := 401, tc.body
				if calls == 2 && !tc.repeat {
					status, body = 200, `{"choices":[{"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`
				}

				return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})

			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.test", strings.NewReader(`{"input":"fixture"}`))
			if err != nil {
				t.Fatal(err)
			}

			req.Header.Set("Authorization", "Bearer old")

			out, err := h.send(req, modelRequest{mode: tc.mode}, nil)
			if calls != tc.wantCalls || src.refreshes != tc.wantRefresh {
				t.Fatalf("calls %d refreshes %d", calls, src.refreshes)
			}

			if tc.name == "expired" && (err != nil || out.Content != "done") {
				t.Fatalf("retry failed: %v", err)
			}

			if tc.name != "expired" && err == nil {
				t.Fatal("expected failure")
			}

			if tc.name == "billed" && out.promptTokens != 4 {
				t.Fatal("lost usage")
			}
		})
	}
}

func TestExpiredTokenAfterBashDoesNotReplayTool(t *testing.T) {
	a := New(Model{ID: "test", URL: "https://api.openai.com/v1/responses", Responses: true, ChatGPT: true}, nil, "")
	src := &expiredFixture{}
	h := a.backend.(*httpModel)
	h.auth = src
	runs, calls := 0, 0
	a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) {
		runs++
		return shellOutput{Text: "observed"}, nil
	})
	h.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		_, _ = io.Copy(io.Discard, req.Body)
		_ = req.Body.Close()
		status := 200

		var body string

		switch calls {
		case 1:
			body = `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","call_id":"a","name":"bash","arguments":"{\"command\":\"pwd\"}"}]}}` + "\n\n"
		case 2:
			status, body = 401, `{"error":{"code":"token_expired"}}`
		default:
			if req.Header.Get("Authorization") != "Bearer new" {
				t.Error("refreshed token missing")
			}

			body = `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}]}}` + "\n\n"
		}

		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	text, err := a.Turn(t.Context(), "test")
	if err != nil || text != "done" || calls != 3 || runs != 1 || src.refreshes != 1 {
		t.Fatalf("turn failed: %v, calls=%d runs=%d refreshes=%d", err, calls, runs, src.refreshes)
	}
}
