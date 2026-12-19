package cli

import (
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
	c.agent = agent.New(agent.Model{ID: "test", URL: srv.URL, NoAuth: true, Provider: "openai-api", Responses: true, Prices: &agent.Prices{Input: 1, Output: 4, Cached: &rate}}, io.Discard, "")
	on := true
	c.agent.SetCachePolicy(agent.CachePolicy{Retention: "24h", Keepalive: &on})
	c.session = c.agent.Session()

	c.session.Alias = "main"
	if _, err := c.agent.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	c.session.Cache.At = now.Add(-23 * time.Hour)
	c.setInput("draft")

	if c.refreshIdle(now) != nil {
		t.Fatal("refresh during editing")
	}

	c.setInput("")

	cmd := c.refreshIdle(now)
	if cmd == nil || !c.refreshing || c.refreshIdle(now) != nil {
		t.Fatal("missing or overlapping refresh")
	}

	c.Update(cmd())

	if c.refreshing || c.cancel != nil || c.refreshIdle(now.Add(23*time.Hour)) != nil {
		t.Fatal("rearmed refresh")
	}

	report := c.cacheReport()
	for _, want := range []string{"24h requested", "20020 total", "1020 without cache read", "Of which refreshes · 1 requests"} {
		if !strings.Contains(report, want) {
			t.Fatal(report)
		}
	}
}
