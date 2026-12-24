// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestStructuredToolResult(t *testing.T) {
	body := strings.Repeat("a", 30000)
	text := `{"title":"first", "body":"` + body + `", "status":"open"}`
	fields := map[string]any{"body": body, "status": "open", "title": "first"}
	block := &sdk.TextContent{Text: text}

	for _, tc := range []struct {
		name   string
		result *sdk.CallToolResult
		single bool
	}{
		{"duplicate", &sdk.CallToolResult{Content: []sdk.Content{block}, StructuredContent: fields}, true},
		{"different", &sdk.CallToolResult{Content: []sdk.Content{block}, StructuredContent: map[string]any{"status": "closed"}}, false},
		{"error", &sdk.CallToolResult{Content: []sdk.Content{block}, StructuredContent: fields, IsError: true}, false},
		{"mixed", &sdk.CallToolResult{Content: []sdk.Content{block, &sdk.TextContent{Text: "more"}}, StructuredContent: fields}, false},
		{"metadata", &sdk.CallToolResult{Content: []sdk.Content{block}, StructuredContent: fields, Meta: sdk.Meta{"source": "test"}}, false},
		{"annotations", &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text, Annotations: &sdk.Annotations{}}}, StructuredContent: fields}, false},
		{"large ID", &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: `{"id":9007199254740993}`}}, StructuredContent: map[string]any{"id": int64(9007199254740992)}}, false},
		{"duplicate keys", &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: `{"id":1,"id":2}`}}, StructuredContent: map[string]any{"id": 2}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := sdk.NewServer(&sdk.Implementation{Name: "demo", Version: "1"}, nil)
			server.AddTool(&sdk.Tool{Name: "card", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				return tc.result, nil
			})

			remote := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
			defer remote.Close()

			tools := New(Servers{"demo": {URL: remote.URL}})
			defer tools.Close()

			run := func(name, args string) Result {
				t.Helper()

				call, err := tools.Prepare(name, args)
				if err != nil {
					t.Fatal(err)
				}

				got, err := call.Run(t.Context())
				if err != nil {
					t.Fatal(err)
				}

				return got
			}
			run("tool_search", `{"server":"demo"}`)
			got := run("tool_call", `{"name":"mcp__demo__card","arguments":{}}`)

			want, err := json.Marshal(tc.result)
			if err != nil {
				t.Fatal(err)
			}

			if tc.single {
				want = []byte(text)
			}

			if got.Text != string(want) || got.IsError != tc.result.IsError {
				t.Fatalf("got %d bytes (error %t), want %d (error %t)", len(got.Text), got.IsError, len(want), tc.result.IsError)
			}
		})
	}
}
