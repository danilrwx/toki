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
	"errors"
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
		s, err := OpenSessionAt(home, ".", resume)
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
		if _, err := new(Limits).streamResponses(strings.NewReader(raw), false, nil); err == nil {
			t.Fatal("incomplete or unexpected call")
		}
	}
}

func TestResponseDiagnostics(t *testing.T) {
	for _, tc := range []struct{ wire, want string }{
		{`{"type":"error","code":"context_length_exceeded","message":"private-fixture"}`, "context_length_exceeded"},
		{`{"type":"error","error":{"code":"rate_limit_exceeded","message":"private-fixture"}}`, "rate_limit_exceeded"},
		{`{"type":"response.failed","response":{"error":{"code":"invalid_encrypted_content"}}}`, "invalid_encrypted_content"},
		{`{"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"}}}`, "max_output_tokens"},
		{`{"type":"error","code":"private-fixture"}`, "no recognized error code"},
	} {
		_, err := new(Limits).streamResponses(strings.NewReader("data: "+tc.wire), true, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-fixture") {
			t.Fatal(err)
		}
	}
}

func TestOverflowHTTP(t *testing.T) {
	for _, status := range []int{400, 429, 500} {
		body := `{"error":{"code":"context_length_exceeded","message":"private-fixture"},"usage":{"prompt_tokens":42,"completion_tokens":0}}`

		reply, err := rejectedHTTP(&http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil, false)
		if !reply.measured || reply.promptTokens != 42 || strings.Contains(err.Error(), "private-fixture") || errors.Is(err, errContextFull) != (status == 400) {
			t.Fatal(status, err)
		}
	}
}

func TestResponsesToolCommentary(t *testing.T) {
	const (
		delta = `data: {"type":"response.output_text.delta","delta":"partial"}` + "\n"
		part  = `data: {"type":"response.output_text.done","text":"Checking"}` + "\n"
		item  = `data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"Checking"}]}}` + "\n"
		tool  = `{"type":"function_call","call_id":"a","name":"bash","arguments":"{}"}`
		done  = `data: {"type":"response.completed","response":{"status":"completed","output":[` + tool + `]}}`
	)

	first := `data: {"type":"response.output_text.done","output_index":0,"text":"First. "}` + "\n"

	second := strings.ReplaceAll(part+item, `{"type":"response.`, `{"output_index":1,"type":"response.`)
	for _, tc := range []struct{ events, want string }{{first + second, "First. Checking"}, {second + first, "First. Checking"}, {delta, ""}, {part, "Checking"}, {item, "Checking"}, {delta + part + item, "Checking"}} {
		got, err := new(Limits).streamResponses(strings.NewReader(tc.events+done), true, nil)
		if err != nil || got.Content != tc.want || len(got.Items) != 1 || string(got.Items[0]) != tool || len(got.Calls) != 1 {
			t.Fatal(got, err)
		}
	}

	if _, err := new(Limits).streamResponses(strings.NewReader(part+item), true, nil); err == nil {
		t.Fatal("accepted an incomplete response")
	}

	final := strings.Replace(done, tool, `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Final text"}]},`+tool, 1)
	if got, err := new(Limits).streamResponses(strings.NewReader(part+item+final), true, nil); err != nil || got.Content != "Final text" {
		t.Fatal(got, err)
	}
}
