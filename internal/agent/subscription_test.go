// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/auth"
)

func TestSubscriptionProfileIsolation(t *testing.T) {
	m := Model{Provider: "team", ChatGPT: true, Responses: true, URL: auth.Codex + "/responses"}

	p := auth.Profile{Name: "team", Base: auth.Codex, ChatGPT: true}
	if m.SubscriptionReader(p) == nil {
		t.Fatal("no reader for Codex login")
	}

	for _, other := range []auth.Profile{{Name: "team", Base: auth.OpenAI, ChatGPT: true}, {Name: "other", Base: auth.Codex, ChatGPT: true}, {Name: "team", Base: auth.Codex}} {
		if m.SubscriptionReader(other) != nil {
			t.Fatal("accepted different subscription profile")
		}
	}

	m.URL = auth.OpenAI + "/responses"
	if m.SubscriptionReader(p) != nil {
		t.Fatal("direct login used Codex quota endpoint")
	}
}

func TestCodexUsage(t *testing.T) {
	token := func(id string) string {
		return "fixture." + base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"`+id+`"}}`)) + ".fixture"
	}

	for _, tc := range []struct {
		name   string
		status int
		next   string
		calls  int
		ok     bool
	}{
		{"success", 200, "", 1, true}, {"refresh", 401, "team", 2, true}, {"changed account", 401, "other", 1, false}, {"redirect", 302, "", 1, false}, {"forbidden", 403, "", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := &codexWireToken{token: token("team"), next: token(tc.next)}
			calls := 0
			tr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++

				if r.Method != "GET" || r.URL.String() != "https://chatgpt.com/backend-api/wham/usage" || r.Header.Get("Authorization") != "Bearer "+src.token || r.Header.Get("ChatGPT-Account-Id") != "team" || r.Body != nil {
					t.Fatal("unexpected subscription request")
				}

				res := &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://other.invalid/"}}, Body: io.NopCloser(strings.NewReader("private-fixture"))}
				if tc.status == 200 || calls == 2 {
					res.StatusCode = 200
					res.Body = io.NopCloser(strings.NewReader(`{"rate_limit":{"primary_window":{"limit_window_seconds":18000,"used_percent":25,"reset_at":2000000000},"secondary_window":{"limit_window_seconds":604800,"used_percent":100}}}`))
				}

				return res, nil
			})

			q, err := codexUsage(t.Context(), src, tr)
			if calls != tc.calls || (err == nil) != tc.ok || err != nil && strings.Contains(err.Error(), "private-fixture") {
				t.Fatal(calls, err)
			}

			if tc.ok && (q.FiveHour.Remaining != 75 || q.FiveHour.Reset.Unix() != 2000000000 || q.Weekly.Seen.IsZero() || q.Weekly.Remaining != 0) {
				t.Fatal(q)
			}
		})
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := codexUsage(ctx, &codexWireToken{token: token("team")}, roundTripFunc(func(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() }))
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestCodexUsageDoesNotInventLimits(t *testing.T) {
	q, err := decodeCodexUsage(strings.NewReader(`{"rate_limit":{"primary_window":{"limit_window_seconds":18000},"secondary_window":{"limit_window_seconds":18001,"used_percent":20}}}`))
	if err != nil || q != (Limits{}) {
		t.Fatal(q, err)
	}

	for _, data := range []string{"{", "{}" + strings.Repeat(" ", 1<<20)} {
		if _, err := decodeCodexUsage(strings.NewReader(data)); err == nil {
			t.Fatal("accepted truncated or oversized quota response")
		}
	}
}
