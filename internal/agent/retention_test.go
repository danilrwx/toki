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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetentionAndRefresh(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}

		n := calls.Add(1)

		if body["prompt_cache_retention"] != "24h" || body["tools"] == nil || body["prompt_cache_key"] != "session" {
			t.Error("missing cache parameters or tools")
		}

		if n == 2 && (body["tool_choice"] != "none" || body["max_output_tokens"] != float64(refreshOutput)) {
			t.Error("unbounded refresh")
		}

		if n == 1 && body["tool_choice"] != nil {
			t.Error("normal turn restricted")
		}

		_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":10000,"input_tokens_details":{"cached_tokens":9500},"output_tokens":10}}}`+"\n\n")
	}))
	defer server.Close()

	cached := 0.1
	a := New(Model{ID: "test", URL: server.URL, Responses: true, NoAuth: true, Provider: "openai-api", Prices: &Prices{Input: 1, Output: 4, Cached: &cached}}, nil, "")
	on := true
	a.SetCachePolicy(CachePolicy{Retention: "24h", Keepalive: &on})
	s := a.session
	s.cacheKey = "session"

	a.SetAutonomy(Autonomy{Mode: "persistent"})

	if _, err := a.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}

	last := a.Usage()
	if ok, _ := a.CachePlan(time.Now()); ok {
		t.Fatal("too early")
	}

	s.Cache.At = time.Now().Add(-23 * time.Hour)
	if ok, reason := a.CachePlan(time.Now()); !ok {
		t.Fatal(reason)
	}

	cached = 0.9

	if ok, _ := a.CachePlan(time.Now()); ok {
		t.Fatal("uneconomic")
	}

	cached = 0.1

	if _, err := a.RefreshCache(t.Context()); err != nil {
		t.Fatal(err)
	}

	if p := a.Stats().Prefix; !p.Instructions || !p.AppendOnly || !p.Tools || !p.ChoiceChanged {
		t.Fatal(p)
	}

	if s.Total.Requests != 2 || s.Refreshes.Requests != 1 || a.Usage() != last || len(s.Messages) != 3 {
		t.Fatal("incorrect accounting or history")
	}

	if ok, reason := a.CachePlan(time.Now().Add(23 * time.Hour)); ok || reason.Reason != CacheIdleLimit || calls.Load() != 2 {
		t.Fatal(reason)
	}
}

func TestCachePlan(t *testing.T) {
	now := time.Now()
	a := New(Model{Responses: true, ChatGPT: true, URL: "https://api.openai.com/v1/responses"}, nil, "")
	a.idle.ready = true

	a.session.Cache = CacheSample{Input: 10000, Read: 9000, At: now.Add(-4 * time.Minute)}
	if ok, _ := a.CachePlan(now); !ok || a.Retention() != "auto" {
		t.Fatal("expected smart keepalive without forced retention")
	}

	on := true
	a.SetCachePolicy(CachePolicy{Retention: "in-memory", Keepalive: &on})

	if ok, reason := a.CachePlan(now); !ok {
		t.Fatal(reason)
	}

	if ok, _ := a.CachePlan(now.Add(2 * time.Minute)); ok {
		t.Fatal("late refresh")
	}

	a.session.Cache.Read = 1000
	if ok, _ := a.CachePlan(now); ok {
		t.Fatal("poor hit rate")
	}

	a.session.Cache.Read = 9000
	off := false
	a.SetCachePolicy(CachePolicy{Retention: "auto", Keepalive: &off})

	if ok, _ := a.CachePlan(now); ok {
		t.Fatal("disabled")
	}
}

func TestRetentionCompatibility(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)

		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}

		if _, ok := body["prompt_cache_retention"]; ok {
			http.Error(w, `{"error":{"param":"prompt_cache_retention","message":"private fixture"}}`, 400)
			return
		}

		_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}}`+"\n\n")
	}))
	defer server.Close()

	a := New(Model{ID: "test", URL: server.URL, Responses: true, NoAuth: true, Provider: "openai-api"}, nil, "")
	if _, err := a.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}

	a.SetCachePolicy(CachePolicy{Retention: "24h"})

	_, err := a.Turn(t.Context(), "task")

	var issue RequestIssue
	if !errors.As(err, &issue) || issue.Kind != RetentionRejected || strings.Contains(err.Error(), "private fixture") || calls.Load() != 2 {
		t.Fatal("expected safe diagnostic without retry")
	}
}

func TestPeriodicRefreshBudget(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)

		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}

		if (n == 2 || n == 3) && (body["tool_choice"] != "none" || body["max_output_tokens"] != float64(refreshOutput)) {
			t.Error("unexpected background tools or output limit")
		}

		_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":10000,"input_tokens_details":{"cached_tokens":9500},"output_tokens":10}}}`+"\n\n")
	}))
	defer server.Close()

	rate := 0.1

	a := New(Model{ID: "test", URL: server.URL, Responses: true, NoAuth: true, Provider: "openai-api", Prices: &Prices{Input: 1, Output: 4, Cached: &rate}}, nil, "")
	now := time.Now()

	a.now = func() time.Time { return now }
	if _, err := a.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}

	s := a.session
	last := a.Usage()

	for range 2 {
		now = now.Add(4 * time.Minute)

		if _, err := a.RefreshCache(t.Context()); err != nil {
			t.Fatal(err)
		}

		if ok, _ := a.CachePlan(now); ok {
			t.Fatal("immediate repeat")
		}
	}

	now = now.Add(4 * time.Minute)

	if _, d := a.CachePlan(now); d.Reason != CacheExpensive {
		t.Fatal(d)
	}

	if _, err := a.RefreshCache(t.Context()); err == nil {
		t.Fatal(err)
	}

	if calls.Load() != 3 || s.Refreshes.Requests != 2 || s.Total.Requests != 3 || last != a.Usage() || len(s.Messages) != 3 {
		t.Fatal("wrong refresh accounting")
	}

	if _, err := a.Turn(t.Context(), "continue"); err != nil {
		t.Fatal(err)
	}

	if ok, reason := a.CachePlan(now.Add(4 * time.Minute)); !ok {
		t.Fatal("budget not reset", reason)
	}
}

func TestSubscriptionIdleBudget(t *testing.T) {
	now := time.Now()
	a := New(Model{Responses: true, ChatGPT: true, URL: "https://api.openai.com/v1/responses"}, nil, "")
	a.idle = idleBudget{ready: true, first: CacheSample{At: now.Add(-12 * time.Minute), Read: 9000}, spent: Usage{Requests: 2, Input: 20000, Cached: 18000, Output: 20}}

	a.session.Cache = CacheSample{At: now.Add(-4 * time.Minute), Input: 10000, Read: 9000}
	if ok, reason := a.CachePlan(now); !ok {
		t.Fatal(reason)
	}

	a.policy.MaxIdle = 12 * time.Minute
	if ok, reason := a.CachePlan(now); ok || reason.Reason != CacheIdleLimit {
		t.Fatal(reason)
	}

	a.policy.MaxIdle = 0

	a.idle.spent.Output = 1600
	if ok, reason := a.CachePlan(now); ok || reason.Reason != CacheExpensive {
		t.Fatal(reason)
	}
}

func TestRefreshStopsOnFailure(t *testing.T) {
	for _, code := range []int{200, 400} {
		var calls atomic.Int32

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":10000,"input_tokens_details":{"cached_tokens":0},"output_tokens":10}}}`+"\n\n")
		}))
		rate := 0.1
		a := New(Model{ID: "test", URL: server.URL, Responses: true, NoAuth: true, Provider: "openai-api", Prices: &Prices{Input: 1, Output: 4, Cached: &rate}}, nil, "")
		a.idle.ready = true
		a.session.Cache = CacheSample{At: time.Now().Add(-4 * time.Minute), Input: 10000, Read: 9500}
		_, err := a.RefreshCache(t.Context())

		server.Close()

		if (err == nil) != (code == 200) || calls.Load() != 1 {
			t.Fatal(code, err)
		}

		if ok, reason := a.CachePlan(time.Now().Add(4 * time.Minute)); ok || (reason.Reason != CacheMissed && reason.Reason != CacheFailed) {
			t.Fatal(reason)
		}
	}
}
