// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/auth"
)

type codexWireToken struct {
	token, next string
	refreshes   int
}

func (s *codexWireToken) Token(context.Context) (string, error) { return s.token, nil }
func (s *codexWireToken) RefreshRejected(_ context.Context, _ string) (string, error) {
	s.refreshes++
	return s.next, nil
}

func TestCodexWireRetriesBare401(t *testing.T) {
	for _, tc := range []struct {
		name, nextAccount string
		calls             int
	}{{"same account", "account", 2}, {"account changed", "other", 1}} {
		t.Run(tc.name, func(t *testing.T) {
			token := func(prefix, account string) string {
				return prefix + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"`+account+`"}}`)) + ".signature"
			}
			src := &codexWireToken{token: token("old", "account"), next: token("new", tc.nextAccount)}
			h := newHTTPModel(provider{URL: auth.Codex + "/responses", Responses: true, ChatGPT: true}, t.TempDir())
			h.auth = src
			calls := 0

			var first []byte

			h.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				data, err := io.ReadAll(r.Body)
				_ = r.Body.Close()

				if err != nil {
					t.Fatal(err)
				}

				if r.URL.String() != auth.Codex+"/responses" || r.Header.Get("ChatGPT-Account-Id") != "account" || r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("Session-Id") != "session" {
					t.Fatal("wrong Codex route or headers")
				}

				switch calls {
				case 1:
					first = data
					if r.Header.Get("Authorization") != "Bearer "+src.token || !bytes.Contains(data, []byte(`"role":"developer"`)) || !bytes.Contains(data, []byte(`"prompt_cache_key":"prefix"`)) {
						t.Fatal("wrong Codex request")
					}

					return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader(`{"detail":"token expired"}`))}, nil
				case 2:
					if r.Header.Get("Authorization") != "Bearer "+src.next || !bytes.Equal(data, first) {
						t.Fatal("changed request on retry")
					}

					body := `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}}` + "\n\n"

					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
				default:
					t.Fatal("unexpected request")
					return nil, nil
				}
			})
			history := []message{{Role: "system", Content: "Be concise"}, {Role: "user", Content: "Hello"}}

			out, err := h.Complete(t.Context(), modelRequest{history: history, cacheKey: "session", promptKey: "prefix"})
			if calls != tc.calls || src.refreshes != 1 || history[0].Role != "system" || (tc.calls == 2 && (err != nil || out.Content != "ok")) || (tc.calls == 1 && err == nil) {
				t.Fatal("inconsistent Codex recovery", err, calls, src.refreshes)
			}
		})
	}
}
