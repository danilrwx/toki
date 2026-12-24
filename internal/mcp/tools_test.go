// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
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

func TestImageResult(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n")
	image := func(data []byte, media string) sdk.Content {
		return &sdk.ImageContent{Data: data, MIMEType: media}
	}

	large := append(append([]byte{}, png...), make([]byte, maxImageSize)...)

	many := make([]sdk.Content, maxImages+1)
	for i := range many {
		many[i] = image(png, "image/png")
	}

	for _, tc := range []struct {
		name   string
		result *sdk.CallToolResult
		images int
		want   string
	}{
		{"png", &sdk.CallToolResult{Content: []sdk.Content{image(png, "image/png"), &sdk.TextContent{Text: "caption"}}}, 1, `"text":"[Image 1]"`},
		{"sniffed", &sdk.CallToolResult{Content: []sdk.Content{image(png, "image/tiff")}}, 1, `"text":"[Image 1]"`},
		{"unsupported", &sdk.CallToolResult{Content: []sdk.Content{image([]byte("II*\x00"), "image/tiff")}}, 0, "[Image omitted: unsupported image/tiff]"},
		{"declared", &sdk.CallToolResult{Content: []sdk.Content{image([]byte("<svg/>"), "Text/HTML; charset=utf-8")}}, 0, "[Image omitted: unsupported text/html]"},
		{"oversized", &sdk.CallToolResult{Content: []sdk.Content{image(large, "image/png")}}, 0, fmt.Sprintf("[Image omitted: %d bytes over limit]", len(large))},
		{"error", &sdk.CallToolResult{Content: []sdk.Content{image(png, "image/png"), &sdk.TextContent{Text: "denied"}}, IsError: true}, 0, "[Image omitted: tool error]"},
		{"limit", &sdk.CallToolResult{Content: many}, maxImages, fmt.Sprintf("[Image omitted: limit of %d images]", maxImages)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runTool(t, tc.result)

			if len(got.Images) != tc.images {
				t.Fatalf("got %d images, want %d", len(got.Images), tc.images)
			}

			for _, url := range got.Images {
				if url != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(png) {
					t.Fatalf("unexpected image URL prefix %q", url[:30])
				}
			}

			if !strings.Contains(got.Text, tc.want) || len(got.Text) > 1024 {
				t.Fatalf("got %d text bytes without %q", len(got.Text), tc.want)
			}
		})
	}
}

func runTool(t *testing.T, result *sdk.CallToolResult) Result {
	t.Helper()

	server := sdk.NewServer(&sdk.Implementation{Name: "demo", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{Name: "card", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return result, nil
	})

	remote := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
	defer remote.Close()

	tools := New(Servers{"demo": {URL: remote.URL}})
	defer tools.Close()

	call, err := tools.Prepare("tool_search", `{"server":"demo"}`)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := call.Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	call, err = tools.Prepare("tool_call", `{"name":"mcp__demo__card","arguments":{}}`)
	if err != nil {
		t.Fatal(err)
	}

	got, err := call.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	return got
}
