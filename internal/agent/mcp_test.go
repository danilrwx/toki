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
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danilrwx/toki/internal/mcp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPDeferred(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("FIXTURE_SECRET", "fixture-key")

	var calls, connections, steps atomic.Int32

	server := sdk.NewServer(&sdk.Implementation{Name: "demo", Version: "1"}, nil)
	for _, name := range []string{"ping", "other"} {
		server.AddTool(&sdk.Tool{Name: name, InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			calls.Add(1)

			if req.Params.Name != "ping" || string(req.Params.Arguments) != `{"n":42}` {
				t.Error("unexpected MCP request")
			}

			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "MCP reply"}}}, nil
		})
	}

	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connections.Add(1)

		if r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Error("missing MCP header")
		}

		handler.ServeHTTP(w, r)
	}))
	defer remote.Close()

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)

		body := string(data)
		if strings.Contains(body, "fixture-key") || strings.Contains(body, remote.URL) || strings.Contains(body, "mcp__demo__other") {
			t.Error("credential, URL or unselected tool leaked")
		}

		var fn, args string

		switch steps.Add(1) {
		case 1:
			if !strings.Contains(body, "tool_search") || strings.Contains(body, "mcp__demo__ping") || connections.Load() != 0 {
				t.Error("not deferred")
			}

			fn, args = "tool_search", `{"server":"demo","query":"ping"}`
		case 2:
			if !strings.Contains(body, `"name":"mcp__demo__ping"`) {
				t.Error("no discovered schema", body)
			}

			fn, args = "mcp__demo__ping", `{"n":42}`
		default:
			if !strings.Contains(body, "MCP reply") {
				t.Error("missing result", body)
			}

			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"done"}}]}`)

			return
		}

		_, _ = fmt.Fprintf(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"call%d","type":"function","function":{"name":%q,"arguments":%q}}]}}]}`, steps.Load(), fn, args)
	}))
	defer provider.Close()

	m := Model{ID: "test", URL: provider.URL + "/chat/completions", NoAuth: true}
	a := New(m, io.Discard, "")
	a.SetServers(mcp.Servers{"demo": {URL: remote.URL, Headers: map[string]string{"Authorization": "Bearer ${FIXTURE_SECRET}"}}})

	answer, err := a.Turn(t.Context(), "task")
	if err != nil || answer != "done" || calls.Load() != 1 {
		t.Fatal(answer, err, calls.Load())
	}
}
