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

package mcp

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestOverrides(t *testing.T) {
	dir := t.TempDir()

	plugin := filepath.Join(dir, "plugins", "shared")
	if err := os.MkdirAll(plugin, 0o700); err != nil {
		t.Fatal(err)
	}

	write := func(path, text string) {
		t.Helper()

		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins/shared/.mcp.json", `{"mcpServers":{"loop":{"url":"https://loop.example/mcp","description":"demo"},"wiki":{"url":"https://wiki.example/mcp"}}}`)
	write("mcp.yaml", "servers:\n  loop: {disabled: true}\n  wiki: {url: https://override.example/mcp}\n")

	servers, err := Load(dir)
	if err != nil || len(servers) != 1 || servers["wiki"].URL != "https://override.example/mcp" {
		t.Fatal(servers, err)
	}

	for _, bad := range []string{"servers: {test: {url: 'http://example.test'}}", "servers: {x: {typo: bad}}", "servers: {x: {url: 'https://test', command: bash}}", "servers: {}\n---\nservers: {}"} {
		write("mcp.yaml", bad)

		if _, err := Load(dir); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestStdio(t *testing.T) {
	if os.Getenv("TOKI_MCP_FIXTURE") == "1" {
		if os.Getenv("SECRET") != "" || os.Getenv("CHOSEN") != "ok" || os.Getenv("https_proxy") != "http://override.invalid:3128" || os.Getenv("no_proxy") != "localhost" {
			os.Exit(2)
		}

		s := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "1"}, nil)
		s.AddTool(&sdk.Tool{Name: "ping", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"n": map[string]any{"type": "integer"}}, "additionalProperties": false}}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "pong"}}}, nil
		})

		if err := s.Run(context.Background(), &sdk.StdioTransport{}); err != nil {
			os.Exit(3)
		}

		os.Exit(0)
	}

	t.Setenv("SECRET", "not-for-server")
	t.Setenv("https_proxy", "http://parent.invalid:3128")
	t.Setenv("no_proxy", "localhost")
	t.Setenv("SELECTED", "ok")

	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	hub := New(Servers{"test": {Command: bin, Args: []string{"-test.run=^TestStdio$"}, Env: map[string]string{"TOKI_MCP_FIXTURE": "1", "CHOSEN": "${SELECTED}", "https_proxy": "http://override.invalid:3128"}}})
	defer hub.Close()

	run := func(name, args string) (Result, error) {
		prepared, err := hub.Prepare(name, args)
		if err != nil {
			return Result{}, err
		}

		return prepared.Run(t.Context())
	}
	if _, err := run("tool_call", `{"name":"mcp__test__ping","arguments":{}}`); err == nil {
		t.Fatal("called undiscovered tool")
	}

	if _, err := run("tool_search", `{"server":"test"}`); err != nil {
		t.Fatal(err)
	}

	for _, raw := range []string{`{"name":"mcp__test__ping","arguments":{"n":"bad"}}`, `{"name":"mcp__test__ping","arguments":null}`, `{"name":"mcp__test__ping","arguments":{"other":false}}`, `{"name":"mcp__test__ping","arguments":{}}{}`} {
		if _, err := hub.Prepare("tool_call", raw); err == nil {
			t.Fatal("accepted invalid tool arguments")
		}
	}

	if got, err := run("tool_call", `{"name":"mcp__test__ping","arguments":{}}`); err != nil || got.Text != "pong" {
		t.Fatal(got, err)
	}
}
