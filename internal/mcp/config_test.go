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
		if os.Getenv("SECRET") != "" || os.Getenv("CHOSEN") != "ok" {
			os.Exit(2)
		}

		s := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "1"}, nil)
		s.AddTool(&sdk.Tool{Name: "ping", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "pong"}}}, nil
		})

		if err := s.Run(context.Background(), &sdk.StdioTransport{}); err != nil {
			os.Exit(3)
		}

		os.Exit(0)
	}

	t.Setenv("SECRET", "not-for-server")
	t.Setenv("SELECTED", "ok")

	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	hub := New(Servers{"test": {Command: bin, Args: []string{"-test.run=^TestStdio$"}, Env: map[string]string{"TOKI_MCP_FIXTURE": "1", "CHOSEN": "${SELECTED}"}}})
	defer hub.Close()

	if _, err := hub.Call(t.Context(), "mcp__test__ping", "{}"); err == nil {
		t.Fatal("called undiscovered tool")
	}

	if _, err := hub.Call(t.Context(), "tool_search", `{"server":"test"}`); err != nil {
		t.Fatal(err)
	}

	if got, err := hub.Call(t.Context(), "mcp__test__ping", "{}"); err != nil || got != "pong" {
		t.Fatal(got, err)
	}
}
