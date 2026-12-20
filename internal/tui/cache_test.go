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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danilrwx/toki/internal/agent"
)

func TestIdleCacheRefresh(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":10000,"input_tokens_details":{"cached_tokens":9500},"output_tokens":10}}}`+"\n\n")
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

	c.Update(cmd())

	if c.operation == refreshingCache || c.cancel != nil || c.refreshIdle(now.Add(23*time.Hour)) != nil {
		t.Fatal("rearmed refresh")
	}

	report := c.cacheReport()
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
	if got := prefixChanges(p); got != "Local prefix stable · cause unknown" {
		t.Fatal(got)
	}

	p.AppendOnly = false

	p.Compacted = true
	if got := prefixChanges(p); got != "Changed: history (context compacted)" {
		t.Fatal(got)
	}

	p.AppendOnly = true
	p.Compacted = false
	p.Tools = false

	p.Added = []string{"tool_call"}
	if got := prefixChanges(p); got != "Changed: tools +tool_call" {
		t.Fatal(got)
	}
}
