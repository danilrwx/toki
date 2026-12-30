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

package tui

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danilrwx/toki/internal/config"
)

func TestReloadAtomic(t *testing.T) {
	c := testChat(t)
	t.Cleanup(func() { _ = c.catalogs.Close() })

	dir := c.workspace.Root
	c.cfg.Paths = config.Paths{Home: dir, Config: dir, Project: dir, Cache: dir}
	write := func(name, value string) {
		t.Helper()

		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	const document = "models:\n  main: {id: model-primary, url: 'https://example.test'}\nui: {show_bash: true, scroll_lines: 2, statusline: {left: [], right: []}}\n"
	write("config.yaml", document)
	write("mcp.yaml", "servers:\n  example: {command: fixture}\n")
	c.execute("/reload")

	if !c.expanded || c.view.MouseWheelDelta != 2 || c.statusRows() != 0 || len(c.cfg.Servers) != 1 || c.workspace.Root != filepath.Join(dir, "skills") {
		t.Fatal(c.View())
	}

	write("config.yaml", strings.Replace(document, "true", "false", 1)+"#"+strings.Repeat("x", 4<<20))
	c.execute("/reload")

	if !c.expanded {
		t.Fatal("accepted oversized config during reload")
	}

	if _, err := c.cfg.Paths.Read(c.cfg.Path); err == nil {
		t.Fatal("accepted oversized config at startup")
	}

	write("config.yaml", strings.Replace(document, "true", "false", 1))
	write("mcp.yaml", "not: valid")
	c.execute("/reload")

	if !c.expanded || len(c.cfg.Servers) != 1 {
		t.Fatal("partial reload")
	}

	write("mcp.yaml", "servers: {}")
	write("config.yaml", strings.Replace(document, "example.test", "other.test", 1))
	c.execute("/reload")

	if c.cfg.Models["main"].URL != "https://example.test" || len(c.cfg.Servers) != 1 {
		t.Fatal("changed endpoint")
	}
}

func TestReloadThemeAndNoColor(t *testing.T) {
	c := testChat(t)
	t.Cleanup(func() { _ = c.catalogs.Close() })

	dir := c.workspace.Root
	c.cfg.Paths = config.Paths{Home: dir, Config: dir, Project: dir, Cache: dir}
	write := func(ui string) {
		t.Helper()

		contents := "models:\n  main: {id: model-primary, url: 'https://example.test'}\nui: {" + ui + "}\n"
		if err := os.WriteFile(c.cfg.Path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	c.message("", "```go\nhello\n```")
	write("theme: github-dark, code_background: true, prompt_background: true")
	c.execute("/reload")

	if c.cfg.Palette == nil || c.codeBackground == nil || c.promptBackground == nil {
		t.Fatal("theme not applied")
	}

	if !strings.Contains(c.View(), "\x1b[48;2;") {
		t.Fatal("theme absent from view")
	}

	c.cfg.NoColor = true
	if strings.ContainsRune(c.View(), '\x1b') {
		t.Fatal("no-color emitted escape sequences")
	}

	write("theme: does-not-exist")
	c.execute("/reload")

	if c.cfg.Palette == nil || c.codeBackground == nil || c.promptBackground == nil {
		t.Fatal("failed reload changed active theme")
	}

	c.cfg.NoColor = false

	write("theme: ansi, code_background: true, prompt_background: true")
	c.execute("/reload")

	if c.cfg.Palette != nil || c.codeBackground != nil || c.promptBackground != nil {
		t.Fatal("ansi retained theme background")
	}
}

func TestReloadRunningSkillReader(t *testing.T) {
	c := testChat(t)
	t.Cleanup(func() { _ = c.catalogs.Close() })

	dir := c.workspace.Root

	c.cfg.Paths = config.Paths{Home: dir, Config: dir, Project: dir, Cache: dir}
	if err := os.WriteFile(c.cfg.Path, []byte("models:\n  main: {id: model-primary, url: 'https://example.test'}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	add := func(base, body string) {
		path := filepath.Join(dir, base, "demo")
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	add(".skills", "original")
	c.execute("/reload")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	const read = `cat "$TOKI_SKILLS/demo/SKILL.md"`

	cmd := exec.CommandContext(ctx, "bash", "--noprofile", "--norc", "-c", "read -r line && "+read)
	cmd.Dir = dir
	cmd.Env = []string{"TOKI_SKILLS=" + c.cfg.Bash.SkillDir}

	var out bytes.Buffer

	cmd.Stdout = &out

	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = in.Close()

		if cmd.ProcessState == nil {
			cancel()

			_ = cmd.Wait()
		}
	}()

	add("skills", "installed")
	c.execute("/reload")

	if _, err := in.Write([]byte("go\n")); err != nil {
		t.Fatal(err)
	}

	if err := cmd.Wait(); err != nil || out.String() != "original" {
		t.Fatal(out.String(), err)
	}

	result, err := c.agent.RunLocal(ctx, read, true)
	if err != nil || result != "exit 0\ninstalled" {
		t.Fatal(result, err)
	}
}
