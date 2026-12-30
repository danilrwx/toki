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

package tui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danilrwx/toki/internal/agent"
)

func TestIdleCacheRefresh(t *testing.T) {
	for _, cached := range []int{9500, 0} {
		t.Run(fmt.Sprint(cached), func(t *testing.T) { checkIdleCacheRefresh(t, cached) })
	}
}

func checkIdleCacheRefresh(t *testing.T, cached int) {
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		read := 9500
		if calls.Add(1) > 1 {
			read = cached
		}

		_, _ = fmt.Fprintf(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":10000,"input_tokens_details":{"cached_tokens":%d},"output_tokens":10}}}`+"\n\n", read)
	}))
	defer srv.Close()

	c := testChat(t)
	rate := 0.1
	c.agent = agent.New(agent.Model{ID: "test", URL: srv.URL, NoAuth: true, Provider: "openai-api", Responses: true, Prices: &agent.Prices{Input: 1, Output: 4, Cached: &rate}}, nil, "")
	on := true
	c.agent.SetCachePolicy(agent.CachePolicy{Retention: "24h", Keepalive: &on})

	c.agent.Session().Alias = "main"
	if _, err := c.agent.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	c.agent.Session().Cache.At = now.Add(-23 * time.Hour)
	c.setInput("draft")

	if c.refreshIdle(now) != nil {
		t.Fatal("refresh during editing")
	}

	c.setInput("")

	cmd := c.refreshIdle(now)
	if cmd == nil || c.operation != refreshingCache || c.refreshIdle(now) != nil {
		t.Fatal("missing or overlapping refresh")
	}

	result := cmd()

	c.Update(tick{})
	c.Update(result)

	if c.operation == refreshingCache || c.cancel != nil || c.refreshIdle(now.Add(23*time.Hour)) != nil {
		t.Fatal("rearmed refresh")
	}

	report := c.cacheReport()
	if cached == 0 {
		if len(c.thread) != 1 || !strings.Contains(c.thread[0].text, "Cache miss (keepalive)") || !strings.Contains(report, "Cached 9500 → 0 · gap 23h") || !strings.Contains(report, "Changed: tool choice") {
			t.Fatal(c.thread, report)
		}

		return
	}

	if len(c.thread) != 0 {
		t.Fatal(c.thread)
	}

	for _, want := range []string{"24h requested", "20020 total", "1020 without cache read", "Of which refreshes · 1 requests"} {
		if !strings.Contains(report, want) {
			t.Fatal(report)
		}
	}
}

func TestCacheRefreshMessages(t *testing.T) {
	for _, tc := range []struct {
		m    refreshResult
		want string
	}{
		{refreshResult{usage: agent.Usage{Input: 5000, Cached: 4500, Complete: true, CacheKnown: true}}, "90.0% hit"},
		{refreshResult{usage: agent.Usage{Input: 5000, Complete: true, CacheKnown: true}}, "missed"},
		{refreshResult{err: context.Canceled}, "cancelled"},
		{refreshResult{err: errors.New("provider HTTP 400")}, "failed · provider HTTP 400"},
		{refreshResult{}, "incomplete counters"},
	} {
		if label := tc.m.label(); !strings.Contains(label, tc.want) {
			t.Fatal(label)
		}
	}
}

func TestCacheAlertDiagnosis(t *testing.T) {
	p := agent.PrefixReport{Known: true, Model: true, Tools: true, Key: true, Instructions: true, AppendOnly: true}
	if got := cacheDiagnosis(agent.CacheAlert{Prefix: p}); got != "Local prefix stable · likely provider-side" {
		t.Fatal(got)
	}

	if got := cacheDiagnosis(agent.CacheAlert{Prefix: p, LongGap: true}); got != "Local prefix stable · cache likely expired" {
		t.Fatal(got)
	}

	if got := cacheDiagnosis(agent.CacheAlert{Prefix: agent.PrefixReport{Known: true, First: true}, LongGap: true}); got != "Previous prefix unavailable · cause unknown" {
		t.Fatal(got)
	}

	p.AppendOnly = false

	p.Compacted = true
	if got := cacheDiagnosis(agent.CacheAlert{Prefix: p, LongGap: true}); got != "Changed: history (context compacted)" {
		t.Fatal(got)
	}

	p.AppendOnly = true
	p.Compacted = false
	p.Tools = false

	p.Added = []string{"tool_call"}
	if got := cacheDiagnosis(agent.CacheAlert{Prefix: p, LongGap: true}); got != "Changed: tools +tool_call" {
		t.Fatal(got)
	}
}
