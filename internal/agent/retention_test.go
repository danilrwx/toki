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
	a := New(Model{ID: "test", URL: server.URL, Responses: true, NoAuth: true, Provider: "openai-api", Prices: &Prices{Input: 1, Output: 4, Cached: &cached}}, io.Discard, "")
	on := true
	a.SetCachePolicy(CachePolicy{Retention: "24h", Keepalive: &on})
	s := a.session
	s.cacheKey = "session"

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

	if s.Total.Requests != 2 || s.Refreshes.Requests != 1 || a.Usage() != last || len(s.Messages) != 3 {
		t.Fatal("incorrect accounting or history")
	}

	s.Cache.At = time.Now().Add(-23 * time.Hour)

	if _, err := a.RefreshCache(t.Context()); err == nil || calls.Load() != 2 {
		t.Fatal("repeated idle request")
	}
}

func TestCachePlan(t *testing.T) {
	now := time.Now()
	a := New(Model{Responses: true, ChatGPT: true, URL: "https://api.openai.com/v1/responses"}, io.Discard, "")
	a.canRefresh = true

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

	a := New(Model{ID: "test", URL: server.URL, Responses: true, NoAuth: true, Provider: "openai-api"}, io.Discard, "")
	if _, err := a.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}

	a.SetCachePolicy(CachePolicy{Retention: "24h"})

	_, err := a.Turn(t.Context(), "task")
	if err == nil || !strings.Contains(err.Error(), "auto") || strings.Contains(err.Error(), "private fixture") || calls.Load() != 2 {
		t.Fatal("expected safe diagnostic without retry")
	}
}
