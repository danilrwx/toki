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

package skills

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/mcp"
)

func repository(t *testing.T, unsafe bool) string {
	t.Helper()

	repo := t.TempDir()
	for _, name := range []string{"first", "second"} {
		dir := filepath.Join(repo, "skills", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}

		for _, file := range []string{"SKILL.md", "helper.sh"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte("instructions for "+name), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}

	if unsafe {
		if err := os.Symlink("/etc/passwd", filepath.Join(repo, "skills", "second", "link")); err != nil {
			t.Fatal(err)
		}
	}

	for _, args := range [][]string{{"init", "-q"}, {"add", "skills"}, {"-c", "user.email=test@example.org", "-c", "user.name=test", "commit", "-qm", "fixture"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo

		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, data)
		}
	}

	return repo
}

func TestInstall(t *testing.T) {
	repo := repository(t, false)

	root := t.TempDir()
	if _, err := (Installer{}).Install(t.Context(), root, "git:"+repo, []string{"first"}); err != nil {
		t.Fatal(err)
	}

	names, err := List(root)
	if err != nil || !slices.Equal(names, []string{"first"}) {
		t.Fatal(names, err)
	}

	if _, err := os.Stat(filepath.Join(root, "first", "helper.sh")); err != nil {
		t.Fatal(err)
	}

	if _, err := (Installer{}).Install(t.Context(), root, repo, nil); err == nil {
		t.Fatal("overwrote existing skill")
	}

	names, err = (Installer{}).Install(t.Context(), t.TempDir(), repo, nil)
	if err != nil || !slices.Equal(names, []string{"first", "second"}) {
		t.Fatal(names, err)
	}

	text, err := (Workspace{Root: root}).Instructions([]string{"first"})
	if err != nil || !strings.Contains(text, "instructions for first") {
		t.Fatal(text, err)
	}

	if _, err := (Workspace{Root: root}).Instructions([]string{"../first"}); err == nil {
		t.Fatal("accepted traversal")
	}
}

func TestUnsafeSkill(t *testing.T) {
	root := t.TempDir()
	if _, err := (Installer{}).Install(t.Context(), root, repository(t, true), nil); err == nil {
		t.Fatal("accepted symlink")
	}

	files, err := os.ReadDir(root)
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestLifecycle(t *testing.T) {
	repo, root := repository(t, false), t.TempDir()
	if _, err := (Installer{}).Install(t.Context(), root, repo, nil); err != nil {
		t.Fatal(err)
	}

	before, err := Info(root, "first")
	if err != nil || before.Source != repo || before.Commit == "" {
		t.Fatal(before, err)
	}

	for _, name := range []string{"first", "second"} {
		if err := os.WriteFile(filepath.Join(repo, "skills", name, "SKILL.md"), []byte("new "+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.CommandContext(t.Context(), "git", "-C", repo, "-c", "user.name=test", "-c", "user.email=test@example.org", "commit", "-qam", "update")

	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}

	if _, err := (Installer{}).Update(t.Context(), root, []string{"first"}); err != nil {
		t.Fatal(err)
	}

	after, err := Info(root, "first")
	if err != nil || after.Commit == before.Commit {
		t.Fatal(after, err)
	}

	text, err := (Workspace{Root: root}).Instructions([]string{"first", "second"})
	if err != nil || !strings.Contains(text, "new first") || !strings.Contains(text, "instructions for second") {
		t.Fatal(text, err)
	}

	if _, err := (Installer{}).Update(t.Context(), root, nil); err != nil {
		t.Fatal(err)
	}

	second, err := Info(root, "second")
	if err != nil || second.Commit != after.Commit {
		t.Fatal(second, err)
	}

	if _, err := Remove(root, []string{"first"}); err != nil {
		t.Fatal(err)
	}

	names, err := List(root)
	if err != nil || !slices.Equal(names, []string{"second"}) {
		t.Fatal(names, err)
	}
}

func TestProtectLocalChanges(t *testing.T) {
	root := t.TempDir()
	if _, err := (Installer{}).Install(t.Context(), root, repository(t, false), nil); err != nil {
		t.Fatal(err)
	}

	helper := filepath.Join(root, "second", "helper.sh")
	if err := os.WriteFile(helper, []byte("local"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := (Installer{}).Update(t.Context(), root, nil); err == nil {
		t.Fatal("overwrote changes")
	}

	if _, err := Remove(root, []string{"first", "second"}); err == nil {
		t.Fatal("removed changes")
	}

	if _, err := Info(root, "first"); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(helper)
	if err != nil || string(data) != "local" {
		t.Fatal(string(data), err)
	}

	if _, err := Remove(root, []string{"../first"}); err == nil {
		t.Fatal("accepted traversal")
	}
}

func TestSources(t *testing.T) {
	for _, repo := range []string{"https://user:pass@example.org/repo", "https://example.org/repo?token=x", "ssh://user:pass@example.org/repo"} {
		if _, err := source(repo); err == nil {
			t.Fatal("accepted credentials")
		}
	}
}

func TestPluginLifecycle(t *testing.T) {
	repo, home := repository(t, false), t.TempDir()
	plugins := filepath.Join(home, "plugins")
	skills := filepath.Join(home, "skills")
	commit := func(manifest string) {
		t.Helper()

		if err := os.WriteFile(filepath.Join(repo, ".mcp.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}

		for _, args := range [][]string{{"add", ".mcp.json"}, {"-c", "user.name=test", "-c", "user.email=test@example.org", "commit", "-qm", "fixture"}} {
			cmd := exec.CommandContext(t.Context(), "git", args...)
			cmd.Dir = repo

			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
		}
	}
	commit(`{"mcpServers":{"loop":{"url":"https://loop.example/mcp"}}}`)

	if _, err := (Installer{}).InstallPlugin(t.Context(), plugins, repo, "shared", false, mcp.StagePlugin); err != nil {
		t.Fatal(err)
	}

	if _, err := (Installer{}).InstallPlugin(t.Context(), plugins, repo, "shared", false, mcp.StagePlugin); err == nil || !strings.Contains(err.Error(), "already installed; run tk plugins update shared") {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(plugins, "occupied"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := (Installer{}).InstallPlugin(t.Context(), plugins, repo, "occupied", false, mcp.StagePlugin); err == nil || strings.Contains(err.Error(), "already installed") {
		t.Fatal(err)
	}

	if _, err := (Installer{}).InstallPlugin(t.Context(), plugins, repo, "duplicate", false, mcp.StagePlugin); err == nil {
		t.Fatal("accepted duplicate MCP server")
	}

	if list, err := (Workspace{Root: skills}).Available(); err != nil || !slices.Equal(list, []string{"first", "second"}) {
		t.Fatal(list, err)
	}

	if text, err := (Workspace{Root: skills}).Instructions([]string{"shared:first"}); err != nil || !strings.Contains(text, "instructions for first") {
		t.Fatal(text, err)
	}

	w := Workspace{Root: skills}
	if err := w.SetDisabled("shared", "first", true); err != nil {
		t.Fatal(err)
	}

	commit(`{"mcpServers":{"bad":{"url":"file:///tmp"}}}`)

	if _, err := (Installer{}).InstallPlugin(t.Context(), plugins, "", "shared", true, mcp.StagePlugin); err == nil {
		t.Fatal("invalid update")
	}

	if _, err := checked(plugins, "shared"); err != nil {
		t.Fatal(err)
	}

	commit(`{"mcpServers":{"outline":{"url":"https://example.test/mcp"}}}`)

	if _, err := (Installer{}).InstallPlugin(t.Context(), plugins, "", "shared", true, mcp.StagePlugin); err != nil {
		t.Fatal(err)
	}

	if names, err := w.Available(); err != nil || !slices.Equal(names, []string{"second"}) {
		t.Fatal(names, err)
	}

	if _, err := Remove(plugins, []string{"shared"}); err != nil {
		t.Fatal(err)
	}

	if list, err := (Workspace{Root: skills}).Available(); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}

	if _, err := (Installer{}).InstallPlugin(t.Context(), plugins, repository(t, true), "unsafe", false, mcp.StagePlugin); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestCheckoutFailureIsolated(t *testing.T) {
	t.Parallel()

	inst := Installer{Checkout: func(context.Context, string, string) (string, error) { return "", context.DeadlineExceeded }}

	root := t.TempDir()
	if _, err := inst.Install(t.Context(), root, "https://example.invalid/repo", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	if _, err := inst.InstallPlugin(t.Context(), root, "https://example.invalid/repo", "demo", false, mcp.StagePlugin); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	if entries, err := os.ReadDir(root); err != nil || len(entries) > 0 {
		t.Fatal("partial install", err)
	}
}
