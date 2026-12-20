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

package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	command "github.com/urfave/cli/v3"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
)

func TestBashCandidates(t *testing.T) {
	root := t.TempDir()
	paths := appPaths{config.Paths{Home: root, Config: filepath.Join(root, "config"), Project: root, Cache: root}}
	check := func(expected string, words ...string) {
		t.Helper()

		var out bytes.Buffer
		if err := paths.run(t.Context(), append([]string{"completion", "--words"}, words...), "dev", nil, &out, &out); err != nil {
			t.Fatal(err)
		}

		if expected == "" && out.Len() != 0 || expected != "" && !slices.Contains(strings.Fields(out.String()), expected) {
			t.Fatalf("%q: expected %q, got %q", words, expected, out.String())
		}
	}
	check("--session", "--se")
	check("skills", "sk")
	check("bash", "completion", "")
	check("zsh", "completion", "z")
	check("fish", "completion", "f")
	check("--apply", "sessions", "prune", "--a")
	check("export", "sessions", "--json", "ex")
	check("--help", "config", "edit", "")
	check("", "sessions", "remove", "chat-1", "")
	check("openai", "login", "op")
	check("openai/gpt-6.3-astra", "-p", "--model", "openai/gpt-6.3")
	check("", "-p", "login", "")
	check("", "--", "login", "")
	check("", "--session", "")

	if entries, err := os.ReadDir(root); err != nil || len(entries) > 0 {
		t.Fatal("Tab wrote user files")
	}

	for _, path := range []string{"plugins/demo/skills/fix/SKILL.md", "plugins/another/skills/fix/SKILL.md", "skills/local/SKILL.md", "mcp.yaml", "custom.yaml"} {
		file := filepath.Join(paths.Config, path)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}

		text := "test"

		switch path {
		case "mcp.yaml":
			text = "servers:\n  fixture:\n    command: never-run\n"
		case "custom.yaml":
			text = "aliases: {fast: openai/gpt-6.3-astra}\n"
		}

		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	check("demo", "plugins", "update", "")
	check("demo:fix", "--skill", "demo:")
	check("local", "skills", "remove", "l")
	check("fixture", "mcp", "tools", "fi")
	check("fast", "--config", filepath.Join(paths.Config, "custom.yaml"), "--model", "fa")
	check("--model=fast", "--config="+filepath.Join(paths.Config, "custom.yaml"), "--model=fa")

	s, err := agent.OpenSessionAt(root, root, false)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Start(agent.Model{ID: "test"}, "test", nil, ""); err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	file := filepath.Join(root, ".local", "share", "toki", "sessions")

	dirs, err := os.ReadDir(file)
	if err != nil || len(dirs) != 1 {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(file, dirs[0].Name(), s.ID(), "session.json"), []byte(`{"alias":"test","title":"private title"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	check(s.ID(), "--session", "chat-")

	paths.Project = t.TempDir()

	check("", "--session", "")
}

func TestBashScript(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "tk"), []byte(`#!/bin/bash
[[ ${!#} == --generate-shell-completion ]] || exit 1
case "$1" in
 '--model' ) echo openai/model;;
 '--skill') echo demo:fix;;
 '--generate-shell-completion') echo skills;;
esac
`), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(home, "my config.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	var script bytes.Buffer
	if err := (appPaths{}).run(t.Context(), []string{"completion", "bash"}, "dev", nil, &script, io.Discard); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("bash", "--noprofile", "--norc", "-c", script.String()+`
set -e
check(){ local want=$1;shift;COMP_WORDS=(tk "$@");COMP_CWORD=$#;__tk_bash_autocomplete;[[ ${COMPREPLY[0]} == "$want" ]]; }
check skills sk
COMP_WORDS=(tk '$(touch unexpected)' '')
COMP_CWORD=2
__tk_bash_autocomplete
[[ ! -e unexpected ]]
check openai/model --model = op
check fix --skill demo : f
check fix --skill = demo : f
check 'my config.yaml' --config my
`)
	cmd.Env = []string{"HOME=" + home, "PATH=" + home + ":/usr/bin:/bin"}

	cmd.Dir = home
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
}

func TestRootAndTreeContract(t *testing.T) {
	parse := func(words []string) (*command.Command, bool) {
		t.Helper()

		root := (appPaths{}).commandTree("dev", nil, io.Discard, io.Discard)

		service := serviceMode(words, root)
		if !service {
			root.Commands = nil
		}

		var selected *command.Command

		if err := root.Walk(func(c *command.Command) error {
			c.Action = func(_ context.Context, c *command.Command) error { selected = c; return nil }
			return nil
		}); err != nil {
			t.Fatal(err)
		}

		if err := root.Run(t.Context(), append([]string{"tk"}, words...)); err != nil {
			t.Fatal(err)
		}

		return selected, service
	}
	for _, tc := range []struct {
		words   []string
		command string
		args    []string
		service bool
	}{
		{nil, "tk", nil, true},
		{[]string{"literal prompt"}, "tk", []string{"literal prompt"}, false},
		{[]string{"-r"}, "tk", nil, false},
		{[]string{"-p", "login"}, "tk", []string{"login"}, false},
		{[]string{"--config=cfg", "login", "openai"}, "login", []string{"openai"}, true},
		{[]string{"sessions", "--json", "export", "chat-123"}, "export", []string{"chat-123"}, true},
	} {
		cmd, service := parse(tc.words)
		if cmd == nil || cmd.Name != tc.command || service != tc.service || !slices.Equal(cmd.Args().Slice(), tc.args) {
			t.Fatal(tc, service)
		}
	}

	cmd, _ := parse([]string{"--skill", "a,b", "--skill", "second"})
	if cmd == nil || !slices.Equal(cmd.StringSlice("skill"), []string{"a,b", "second"}) {
		t.Fatal("repeated skill semantics changed")
	}
}

func TestNativeCompletion(t *testing.T) {
	home := t.TempDir()
	paths := appPaths{config.Paths{Home: home, Config: home, Project: home, Cache: home}}

	for _, shell := range []string{"bash", "zsh", "fish"} {
		var out bytes.Buffer
		if err := paths.run(t.Context(), []string{"completion", shell}, "dev", nil, &out, io.Discard); err != nil || !strings.Contains(out.String(), "github.com/urfave/cli") || strings.Contains(out.String(), "eval ") {
			t.Fatal(shell, err)
		}

		if shell == "zsh" {
			if _, err := exec.LookPath("zsh"); err != nil {
				continue
			}

			cmd := exec.Command("zsh", "-f", "-c", `compdef(){ :; }; compadd(){ [[ $opts[1] == demo:fix ]]; }; _files(){ return 1; }; `+"\n"+out.String()+`
words=(tk --skill demo:f ignored); CURRENT=3; _tk`)

			cmd.Env = []string{"HOME=" + home, "PATH=" + home + ":/usr/bin:/bin"}
			if err := os.WriteFile(filepath.Join(home, "tk"), []byte("#!/bin/sh\n[ \"$*\" = '--skill --generate-shell-completion' ] && echo demo:fix\n"), 0o700); err != nil {
				t.Fatal(err)
			}

			if data, err := cmd.CombinedOutput(); err != nil {
				t.Fatal(err, string(data))
			}
		}
	}

	var out bytes.Buffer
	if err := paths.run(t.Context(), []string{"--model=openai/gpt", completionFlag}, "dev", nil, &out, io.Discard); err != nil || !strings.Contains(out.String(), "--model=openai/gpt") {
		t.Fatal(err, out.String())
	}
}

func TestCompletionUsesCommandFlagsWithoutRunningActions(t *testing.T) {
	dir := t.TempDir()
	paths := appPaths{config.Paths{Home: dir, Project: dir, Config: dir, Cache: dir}}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"sessions", "export"}, "--json"},
		{[]string{"sessions", "prune"}, "--apply"},
		{[]string{"plugins", "remove", "demo"}, ""},
		{[]string{"config", "edit"}, "--help"},
		{[]string{"login"}, "openai"},
		{[]string{"--config"}, ""},
		{[]string{"--", "login"}, ""},
		{[]string{"--version"}, ""},
	} {
		var out bytes.Buffer
		if err := paths.run(t.Context(), append(tc.args, completionFlag), "dev", nil, &out, io.Discard); err != nil {
			t.Fatal(tc.args, err)
		}

		words := strings.Fields(out.String())
		if tc.want == "" && len(words) != 0 || tc.want != "" && !slices.Contains(words, tc.want) || slices.Contains(words, "--model") {
			t.Errorf("%q: %q", tc.args, words)
		}
	}

	if entries, err := os.ReadDir(dir); err != nil || len(entries) > 0 {
		t.Fatal("completion changed user files", entries, err)
	}
}

func TestCompletionRejectsChangedTemplates(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		var out bytes.Buffer
		if err := writeCompletion(&out, shell, "tk "+completionFlag); err == nil || out.Len() != 0 {
			t.Errorf("%s: emitted an unrecognized template", shell)
		}
	}
}
