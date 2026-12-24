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
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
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

	var original string

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)

		var request struct {
			Tools    json.RawMessage
			Messages []message
		}
		if err := json.Unmarshal(data, &request); err != nil {
			t.Error(err)
			return
		}

		if original == "" {
			original = string(request.Tools)
		}

		if string(request.Tools) != original || !strings.Contains(original, "tool_call") || strings.Contains(original, "mcp__demo__ping") {
			t.Error("MCP definitions changed")
		}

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
			if !strings.Contains(request.Messages[len(request.Messages)-1].Content, `"name":"mcp__demo__ping"`) {
				t.Error("no discovered schema", body)
			}

			fn, args = "tool_call", `{"name":"mcp__demo__ping","arguments":{"n":42}}`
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
	a := New(m, nil, "")
	a.SetServers(mcp.Servers{"demo": {URL: remote.URL, Headers: map[string]string{"Authorization": "Bearer ${FIXTURE_SECRET}"}}})

	answer, err := a.Turn(t.Context(), "task")
	if err != nil || answer != "done" || calls.Load() != 1 {
		t.Fatal(answer, err, calls.Load())
	}
}

func TestMCPBatchRejectsBeforeBash(t *testing.T) {
	a := New(Model{}, func(ToolEvent) { t.Fatal("executed a rejected batch") }, "")
	a.SetServers(mcp.Servers{"demo": {URL: "https://fixture.invalid"}})

	requests := 0

	a.backend = modelFunc(func(_ context.Context, _ modelRequest) (completion, error) {
		requests++
		return completion{message: message{Role: "assistant", Calls: []call{invocationFor("a", "bash", `{"command":"echo test"}`), invocationFor("b", "tool_call", `{"name":"mcp__demo__unknown","arguments":{}}`)}}}, nil
	})
	if _, err := a.Turn(t.Context(), "task"); err == nil || !strings.Contains(err.Error(), "3 rejected corrections") {
		t.Fatal("accepted unknown tool or hid the repair limit", err)
	}

	if requests != 4 {
		t.Fatalf("got %d requests, want initial request and three corrections", requests)
	}
}

func TestMCPImageResult(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	// Exceed the text preview limit with a valid image, not a long caption.
	var buf bytes.Buffer

	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&buf, image.NewGray(image.Rect(0, 0, 256, 256))); err != nil {
		t.Fatal(err)
	}

	server := sdk.NewServer(&sdk.Implementation{Name: "demo", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{Name: "snap", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{
			&sdk.ImageContent{Data: buf.Bytes(), MIMEType: "image/png"},
			&sdk.TextContent{Text: "board caption"},
			&sdk.ImageContent{Data: []byte("other"), MIMEType: "image/tiff"},
		}, StructuredContent: map[string]any{"board": "demo"}}, nil
	})

	remote := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
	defer remote.Close()

	a := persistedAgent(t, home)
	a.SetServers(mcp.Servers{"demo": {URL: remote.URL}})

	step := 0

	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		step++
		switch step {
		case 1:
			return completion{message: message{Role: "assistant", Calls: []call{invocationFor("search", "tool_search", `{"server":"demo"}`)}}}, nil
		case 2:
			return completion{message: message{Role: "assistant", Calls: []call{invocationFor("shot", "tool_call", `{"name":"mcp__demo__snap","arguments":{}}`)}}}, nil
		}

		return completion{message: message{Role: "assistant", Content: "ok"}}, nil
	})
	if _, err := a.Turn(t.Context(), "look"); err != nil {
		t.Fatal(err)
	}

	url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	history := a.context("")

	shot := history[len(history)-2]
	if shot.CallID != "shot" || !slices.Equal(shot.Images, []string{url}) || len(shot.Content) > 1024 || !strings.Contains(shot.Content, "board caption") || !strings.Contains(shot.Content, `"board":"demo"`) {
		t.Fatalf("got %d attachments and %d text bytes", len(shot.Images), len(shot.Content))
	}

	// Unsupported formats keep their position and type, never their bytes.
	if !strings.Contains(shot.Content, "[Image omitted: unsupported image/tiff]") || strings.Contains(shot.Content, "b3RoZXI=") {
		t.Error("unsupported image bytes reached the text preview")
	}

	items := a.model.responsesBody(history)["input"].([]any)
	item, ok := items[len(items)-2].(map[string]any)

	parts, _ := item["output"].([]map[string]string)
	if !ok || item["call_id"] != "shot" || item["type"] != "function_call_output" || len(parts) != 2 || parts[0]["text"] != shot.Content || parts[1]["type"] != "input_image" || parts[1]["image_url"] != url {
		t.Fatal("missing Responses tool image")
	}
}

func TestMCPImageBatch(t *testing.T) {
	history := []message{
		{Role: "assistant", Calls: []call{invocationFor("a", "tool_call", `{}`), invocationFor("b", "tool_call", `{}`)}},
		{Role: "tool", CallID: "a", Content: "caption", Images: []string{"data:image/png;base64,QQ==", "data:image/jpeg;base64,Qg=="}},
		{Role: "tool", CallID: "b", Content: "other"},
		{Role: "user", Content: "next"},
	}

	r := modelRequest{history: history}
	messages := r.anthropicBody()["messages"].([]anthropicMessage)
	blocks := messages[1].Content

	parts, ok := blocks[0]["content"].([]map[string]any)
	if !ok || len(parts) != 3 || parts[0]["text"] != "caption" || blocks[0]["tool_use_id"] != "a" || blocks[1]["content"] != "other" {
		t.Error("Anthropic tool result lost its images or caption")
	} else if parts[1]["source"].(map[string]string)["data"] != "QQ==" || parts[2]["source"].(map[string]string)["data"] != "Qg==" {
		t.Error("Anthropic image order changed")
	}

	chat := r.model.chatBody(history)["messages"].([]any)
	if len(chat) != 5 || chat[1].(chatMessage).CallID != "a" || chat[2].(chatMessage).CallID != "b" || chat[4].(chatMessage).Content != "next" {
		t.Fatal("Chat Completions must keep all tool replies together before images")
	}

	data, err := json.Marshal(chat[3])
	if err != nil || !bytes.Contains(data, []byte(`"role":"user"`)) || bytes.Count(data, []byte(`"type":"image_url"`)) != 2 || !bytes.Contains(data, []byte(history[1].Images[1])) {
		t.Fatal("missing Chat Completions images", err)
	}
}

func TestMCPImageCheckpoint(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	s := a.session
	url := "data:image/png;base64,QQ=="

	s.Messages = append(s.Messages,
		message{Role: "user", Content: "old"},
		message{Role: "assistant", Calls: []call{invocationFor("shot", "tool_call", `{}`)}},
		message{Role: "tool", CallID: "shot", MCPOK: true, Content: "caption", Images: []string{url}},
		message{Role: "assistant", Content: "ok"},
		message{Role: "user", Content: "recent"},
		message{Role: "assistant", Content: "ok"},
		message{Role: "user", Content: "now"},
		message{Role: "assistant", Content: "ok"})
	if err := s.save(); err != nil {
		t.Fatal(err)
	}

	if stats := a.ContextStats(); stats.Attachments != 1 || stats.Images != len(url) {
		t.Error("tool image not counted")
	}

	if saved, err := a.Compact(true); err != nil || saved <= 0 {
		t.Fatal("tool image not archived", err)
	}

	disk := Session{dir: s.dir}
	if err := disk.load(); err != nil {
		t.Fatal(err)
	}

	i := len(disk.Messages) - 6
	if m := disk.projection()[i]; len(m.Images) != 0 || !strings.Contains(m.Content, "caption") || m.CallID != "shot" || a.ContextStats().ArchivedImages != 1 {
		t.Fatal("checkpoint must omit only image bytes")
	}

	if err := a.RestoreContext(); err != nil || !slices.Equal(a.context("")[i].Images, []string{url}) || !slices.Equal(disk.Messages[i].Images, []string{url}) {
		t.Fatal("lost tool image on restore", err)
	}
}
