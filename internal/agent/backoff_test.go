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
