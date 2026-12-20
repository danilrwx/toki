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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestResponses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(home)

	var (
		count  atomic.Int32
		key    atomic.Value
		prefix atomic.Value
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)

		var req struct {
			CacheKey string `json:"prompt_cache_key"`
			Model    string
			Store    *bool
			Stream   bool
			Tools    []struct{ Name string }
			Input    json.RawMessage
		}
		if json.Unmarshal(data, &req) != nil || req.Store == nil || *req.Store || !req.Stream || req.Model != "test" || len(req.Tools) != 1 || req.Tools[0].Name != "bash" || r.URL.Path != "/responses" {
			t.Error("invalid request", string(data))
			w.WriteHeader(400)

			return
		}

		n := count.Add(1)
		if n == 1 {
			key.Store(req.CacheKey)
		}

		if req.CacheKey == "" || req.CacheKey != key.Load() {
			t.Error("missing or changed session cache key")
		}

		if r.Header.Get("session-id") != req.CacheKey || r.Header.Get("x-client-request-id") != req.CacheKey {
			t.Error("Responses affinity headers must match the session cache key")
		}

		// Only the closing bracket changes when the next items are appended.
		current := bytes.TrimSuffix(req.Input, []byte("]"))
		if prev := prefix.Load(); prev != nil && !bytes.HasPrefix(current, prev.([]byte)) {
			t.Error("prompt prefix changed across Bash or resume")
		}

		prefix.Store(current)

		output := `[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]`
		if n == 1 {
			output = `[{"type":"reasoning","encrypted_content":"fixture"},{"type":"function_call","call_id":"call-1","name":"bash","arguments":"{\"command\":\"echo run >> count; echo 42\"}"}]`
		} else if !strings.Contains(string(data), `"encrypted_content":"fixture"`) || !strings.Contains(string(data), `"type":"function_call_output"`) || !strings.Contains(string(data), "42") || !strings.Contains(string(data), `"call_id":"call-1"`) {
			t.Error("missing function result or reasoning")
		}

		_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.created\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":%s,\"usage\":{\"input_tokens\":1000,\"input_tokens_details\":{\"cached_tokens\":800},\"output_tokens\":50}}}\n\n", output)
		// A completed event must not wait for EOF.
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
			return
		}

		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
			t.Error("client waited for EOF")
		}
	}))
	defer server.Close()

	m := Model{ID: "test", URL: server.URL + "/responses", NoAuth: true, Responses: true, Provider: "openai-api"}

	for _, resume := range []bool{false, true} {
		s, err := OpenSession(home, resume)
		if err != nil {
			t.Fatal(err)
		}

		a, err := s.Start(m, "openai-api/test", nil, "")
		if err != nil {
			t.Fatal(err)
		}

		if reply, err := a.Turn(t.Context(), strings.Repeat("sample text ", 4096)); err != nil || reply != "ok" {
			t.Fatal(err, reply)
		}

		if !resume {
			u := a.Usage()
			if u.Input != 2000 || u.Output != 100 || u.Cached != 1600 {
				t.Fatal(u)
			}
		}

		s.Close()
	}

	if data, err := os.ReadFile("count"); err != nil || string(data) != "run\n" || count.Load() != 3 {
		t.Fatal("unexpected replay", err)
	}

	for _, raw := range []string{`data: {"type":"response.failed"}`, `data: {"type":"response.function_call_arguments.done"}`, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call"}]}}`} {
		if _, err := new(Limits).parseResponses(strings.NewReader(raw), false); err == nil {
			t.Fatal("incomplete or unexpected call")
		}
	}
}
