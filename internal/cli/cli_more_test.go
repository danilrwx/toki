// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/skills"
)

func cliRoot(t *testing.T) (appPaths, func(args ...string) (string, error)) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))

	paths := appPaths{config.Paths{Home: root, Project: root, Config: filepath.Join(root, "config"), Cache: root}}
	if err := os.MkdirAll(paths.Config, 0o700); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) (string, error) {
		t.Helper()

		var out, log bytes.Buffer

		err := paths.run(t.Context(), args, "v0.6.6", nil, &out, &log)

		return out.String() + log.String(), err
	}

	return paths, run
}

func writeCLI(t *testing.T, path, data string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestConfigCommandEdges(t *testing.T) {
	paths, run := cliRoot(t)
	file := filepath.Join(paths.Config, "config.yaml")

	if _, err := run("config", "bogus"); err == nil || !strings.Contains(err.Error(), "unknown config command") {
		t.Fatal(err)
	}

	if _, err := run("config", "show"); err == nil || !strings.Contains(err.Error(), "configuration missing") {
		t.Fatal(err)
	}

	if _, err := run("config", "validate"); err == nil || !strings.Contains(err.Error(), "invalid or missing") {
		t.Fatal(err)
	}

	writeCLI(t, file, "unknown: true\n")

	if _, err := run("config", "show"); err == nil || !strings.Contains(err.Error(), "configuration missing") {
		t.Fatal(err)
	}

	writeCLI(t, file, "providers: {p: {base_url: https://example.test, key_env: CLI_KEY}}\ndefault: ''\n")

	out, err := run("config", "show")
	if err != nil || !strings.Contains(out, "Default model:") || !strings.Contains(out, "Providers:") || !strings.Contains(out, "p · bearer") {
		t.Fatal(out, err)
	}

	if out, err := run("config", "validate"); err != nil || !strings.Contains(out, "Configuration valid") {
		t.Fatal(out, err)
	}

	// Invalid MCP manifest affects show and validate differently.
	writeCLI(t, filepath.Join(paths.Config, "mcp.yaml"), "servers: [bad\n")

	if _, err := run("config", "show"); err == nil || !strings.Contains(err.Error(), "invalid MCP configuration") {
		t.Fatal(err)
	}

	if _, err := run("config", "validate"); err == nil || !strings.Contains(err.Error(), "invalid MCP configuration") {
		t.Fatal(err)
	}

	_ = os.Remove(filepath.Join(paths.Config, "mcp.yaml"))

	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")

	if _, err := run("config", "edit"); err == nil || !strings.Contains(err.Error(), "set VISUAL or EDITOR") {
		t.Fatal(err)
	}

	marker := filepath.Join(t.TempDir(), "edited")
	editor := filepath.Join(t.TempDir(), "editor.sh")
	writeCLI(t, editor, "#!/bin/sh\nfor arg in \"$@\"; do last=$arg; done\nprintf '%s' \"$last\" > \"$EDITOR_MARKER\"\n")

	if err := os.Chmod(editor, 0o700); err != nil {
		t.Fatal(err)
	}

	t.Setenv("EDITOR", editor+" --flag")
	t.Setenv("EDITOR_MARKER", marker)
	// Remove config so edit creates it first.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}

	if out, err := run("config", "edit"); err != nil {
		t.Fatal(out, err)
	}

	data, err := os.ReadFile(marker)
	if err != nil || string(data) != file {
		t.Fatal(string(data), err)
	}

	if _, err := os.Stat(file); err != nil {
		t.Fatal("edit did not create config", err)
	}
}

func TestServiceModeEdgeCases(t *testing.T) {
	paths, _ := cliRoot(t)
	root := paths.commandTree("dev", nil, io.Discard, io.Discard)

	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"prompt"}, false},
		{[]string{"--", "prompt"}, false},
		{[]string{"--", "login"}, false},
		{[]string{"--config", "file", "login"}, true},
		{[]string{"--config=file", "login"}, true},
		{[]string{"-p", "login"}, false},
		{[]string{"--model", "m", "login"}, false},
		{[]string{"-v"}, false},
		{[]string{"--version"}, false},
		{[]string{"completion"}, true},
		{[]string{"-"}, false},
	}
	for _, tc := range cases {
		if got := serviceMode(tc.args, root); got != tc.want {
			t.Fatalf("%v = %v want %v", tc.args, got, tc.want)
		}
	}

	if rootFlag(root, "missing") != nil {
		t.Fatal("missing flag found")
	}
}

func TestGroupAndOptionalConfigEdges(t *testing.T) {
	paths, run := cliRoot(t)
	if _, err := run("sessions", "bogus"); err == nil || !strings.Contains(err.Error(), "unknown sessions command") {
		t.Fatal(err)
	}

	if _, err := run("mcp", "bogus"); err == nil || !strings.Contains(err.Error(), "unknown MCP command") {
		t.Fatal(err)
	}

	if _, err := run("plugins", "bogus"); err == nil || !strings.Contains(err.Error(), "unknown plugins command") {
		t.Fatal(err)
	}

	if _, err := run("update"); err == nil || !strings.Contains(err.Error(), "renamed executable") {
		t.Fatal("update with missing config should fail after optional config", err)
	}

	if _, err := run("update", "--config", filepath.Join(paths.Config, "missing.yaml")); err == nil {
		t.Fatal("explicit missing config accepted")
	}
}

func TestLoginCommandBranches(t *testing.T) {
	paths, run := cliRoot(t)
	file := filepath.Join(paths.Config, "config.yaml")
	writeCLI(t, file, "providers:\n  local: {base_url: http://127.0.0.1:1, auth: none}\n  api: {base_url: https://example.test, key_env: CLI_TEST_KEY}\n  chat: {auth: chatgpt}\n")
	t.Setenv("CLI_TEST_KEY", "")

	out, err := run("login")
	if err != nil || !strings.Contains(out, "tk login api") || !strings.Contains(out, "tk login chat") || strings.Contains(out, "tk login local") {
		t.Fatal(out, err)
	}

	if _, err := run("login", "local"); err == nil || !strings.Contains(err.Error(), "select a provider") {
		t.Fatal(err)
	}

	if _, err := run("login", "missing"); err == nil || !strings.Contains(err.Error(), "select a provider") {
		t.Fatal(err)
	}

	if _, err := run("logout", "api"); err != nil {
		t.Fatal(err)
	}

	t.Setenv("CLI_TEST_KEY", "set")

	out, err = run("logout", "api")
	if err != nil || !strings.Contains(out, "still set") {
		t.Fatal(out, err)
	}

	if _, err := run("login", "api"); err == nil || !strings.Contains(err.Error(), "already set") {
		t.Fatal(err)
	}

	t.Setenv("CLI_TEST_KEY", "")

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()

	var buf bytes.Buffer

	cfg, err := paths.Inspect(file)
	if err != nil {
		t.Fatal(err)
	}

	if err := login(t.Context(), cfg, "login", "api", in, &buf); err == nil || !strings.Contains(err.Error(), "requires a terminal") {
		t.Fatal(err)
	}
}

func TestMCPCommandBranches(t *testing.T) {
	paths, run := cliRoot(t)
	t.Setenv("HOME", paths.Home)
	writeCLI(t, filepath.Join(paths.Config, "mcp.yaml"), "servers:\n  remote: {url: https://example.test/mcp}\n  local: {command: /bin/echo, args: [hello]}\n")

	out, err := run("mcp", "list")
	if err != nil || !strings.Contains(out, "remote\thttp\tmcp.yaml") || !strings.Contains(out, "local\tstdio\tmcp.yaml") || strings.Contains(out, "example.test") {
		t.Fatal(out, err)
	}

	out, err = run("mcp")
	if err != nil || !strings.Contains(out, "local\tstdio") {
		t.Fatal(out, err)
	}

	if _, err := run("mcp", "tools", "missing"); err == nil || !strings.Contains(err.Error(), "unknown MCP server") {
		t.Fatal(err)
	}

	if _, err := run("mcp", "login", "remote"); err == nil {
		t.Fatal("login without callback support unexpectedly succeeded")
	}

	if _, err := run("mcp", "logout", "remote"); err != nil {
		t.Fatal(err)
	}

	// Direct mcpCommand unknown action and unreadable manifest.
	writeCLI(t, filepath.Join(paths.Config, "config.yaml"), "{}\n")

	cfg, err := paths.Inspect(filepath.Join(paths.Config, "config.yaml"))
	if err != nil {
		t.Fatal("config should exist", err)
	}

	if err := mcpCommand(t.Context(), cfg, paths.Config, "bad", "remote", io.Discard); err == nil || !strings.Contains(err.Error(), "unknown MCP command") {
		t.Fatal(err)
	}

	writeCLI(t, filepath.Join(paths.Config, "mcp.yaml"), "servers: [bad\n")

	if err := mcpCommand(t.Context(), cfg, paths.Config, "list", "", io.Discard); err == nil {
		t.Fatal("broken manifest accepted")
	}

	if _, err := run("mcp", "login", "x"); err == nil {
		t.Fatal("broken manifest accepted by login")
	}
}

func TestPluginCommands(t *testing.T) {
	paths, run := cliRoot(t)
	dir := filepath.Join(paths.Config, "plugins", "demo")

	installer := skills.Installer{Checkout: func(_ context.Context, _ string, dest string) (string, error) {
		writeCLI(t, filepath.Join(dest, "skills", "fix", "SKILL.md"), "# fix\n")
		writeCLI(t, filepath.Join(dest, "mcp.yaml"), "servers:\n  loop: {url: https://loop.example/mcp}\n")

		return "1234567890abcdef", nil
	}}
	if _, err := installer.InstallPlugin(t.Context(), filepath.Join(paths.Config, "plugins"), "file:///demo", "demo", false, mcp.StagePlugin); err != nil {
		t.Fatal(err)
	}

	out, err := run("plugins", "list")
	if err != nil || !strings.Contains(out, "demo\t1234567890ab\t1 skills\tMCP: loop") {
		t.Fatal(out, err)
	}

	out, err = run("plugins", "list", "demo")
	if err != nil || !strings.Contains(out, "demo") {
		t.Fatal(out, err)
	}

	if _, err := run("plugins", "list", "missing"); err == nil {
		t.Fatal("missing plugin listed")
	}

	if _, err := run("plugins", "install", "not-a-repo"); err == nil {
		t.Fatal("invalid install repo accepted")
	}

	if _, err := run("plugins", "remove", "demo"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("plugin not removed")
	}

	// A second installation with the same name is refused.
	if _, err := installer.InstallPlugin(t.Context(), filepath.Join(paths.Config, "plugins"), "file:///demo", "demo", false, mcp.StagePlugin); err != nil {
		t.Fatal("reinstall failed", err)
	}

	if _, err := installer.InstallPlugin(t.Context(), filepath.Join(paths.Config, "plugins"), "file:///demo", "demo", false, mcp.StagePlugin); err == nil {
		t.Fatal("duplicate plugin accepted")
	}

	if _, err := run("plugins", "remove", "missing"); err == nil {
		t.Fatal("missing plugin removed")
	}
}

func TestWhoamiDoctorErrorsAndSessionsEdges(t *testing.T) {
	paths, run := cliRoot(t)
	if _, err := run("whoami"); err == nil || !strings.Contains(err.Error(), "configuration missing") {
		t.Fatal(err)
	}

	writeCLI(t, filepath.Join(paths.Config, "config.yaml"), "providers: {p: {base_url: http://127.0.0.1:1, auth: none}}\n")

	out, err := run("whoami")
	if err != nil || !strings.Contains(out, "Local provider credentials") || !strings.Contains(out, "none · local") {
		t.Fatal(out, err)
	}

	// Doctor reports bad MCP config and missing config.
	writeCLI(t, filepath.Join(paths.Config, "mcp.yaml"), "servers: [bad\n")

	out, err = run("doctor")
	if err != nil || !strings.Contains(out, "MCP          invalid configuration") {
		t.Fatal(out, err)
	}

	_ = os.Remove(filepath.Join(paths.Config, "mcp.yaml"))
	_ = os.Remove(filepath.Join(paths.Config, "config.yaml"))

	out, err = run("doctor")
	if err != nil || !strings.Contains(out, "Config       missing or invalid") {
		t.Fatal(out, err)
	}

	if err := paths.sessions("bad", "", false, false, 0, io.Discard); err == nil {
		t.Fatal("unknown sessions action accepted")
	}

	if err := paths.sessions("prune", "", false, false, 0, io.Discard); err == nil {
		t.Fatal("zero prune age accepted")
	}

	if err := paths.sessions("remove", "chat-1", true, false, 0, io.Discard); err == nil {
		t.Fatal("json remove accepted")
	}

	if err := paths.sessions("export", "chat-999", false, false, 0, io.Discard); err == nil {
		t.Fatal("missing export accepted")
	}

	if _, err := run("sessions", "export", "bad-id"); err == nil {
		t.Fatal("invalid session id exported")
	}
}

func TestProviderAndModelCommandErrors(t *testing.T) {
	paths, run := cliRoot(t)
	writeCLI(t, filepath.Join(paths.Config, "config.yaml"), "providers: {p: {base_url: https://example.test, key_env: CLI_KEY}}\n")

	if out, err := run("providers"); err != nil || !strings.Contains(out, "p") {
		t.Fatal(out, err)
	}

	if _, err := run("models", "missing"); err == nil {
		t.Fatal("unknown provider models accepted")
	}

	if _, err := run("models", "p", "--refresh"); err == nil {
		t.Fatal("refresh without discovery accepted")
	}
}

func TestConversationValidationErrors(t *testing.T) {
	paths, run := cliRoot(t)
	writeCLI(t, filepath.Join(paths.Config, "config.yaml"), "providers: {p: {base_url: https://example.test, key_env: CLI_KEY}}\n")

	for _, args := range [][]string{
		{"-p"},
		{"one", "two"},
		{"--session"},
		{"-p", "--model", "missing", "hi"},
		{"-p", "!!ls"},
		{"-p", "-----BEGIN PRIVATE KEY-----"},
	} {
		if _, err := run(args...); err == nil {
			t.Fatalf("accepted invalid args %v", args)
		}
	}
	// Non-terminal stdin without --print.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()

	var out bytes.Buffer
	if err := paths.run(t.Context(), []string{"prompt"}, "v0.6.6", r, &out, io.Discard); err == nil || !strings.Contains(err.Error(), "stdin is not a terminal") {
		t.Fatal(err)
	}
}

func TestRunConfigErrorWithoutHome(t *testing.T) {
	t.Setenv("HOME", "")

	if err := Run(t.Context(), []string{"--help"}, "dev", nil, io.Discard, io.Discard); err == nil {
		t.Fatal("missing home accepted")
	}
}

func TestMCPHelpAndFormatting(t *testing.T) {
	_, run := cliRoot(t)

	out, err := run("mcp", "login", "--help")
	if err != nil || !strings.Contains(out, "SERVER") {
		t.Fatal(out, err)
	}

	_ = fmt.Sprintf
	_ = httptest.NewServer
	_ = http.MethodGet
	_ = context.Background
	_ = agent.Model{}
}
