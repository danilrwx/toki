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
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/agent"
)

func TestBashCandidates(t *testing.T) {
	root := t.TempDir()
	paths := appPaths{home: root, config: filepath.Join(root, "config"), project: root, cache: root}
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
	check("openai", "login", "op")
	check("openai/gpt-6.3-astra", "-p", "--model", "openai/gpt-6.3")
	check("", "-p", "login", "")
	check("", "--", "login", "")
	check("", "--session", "")

	if entries, err := os.ReadDir(root); err != nil || len(entries) > 0 {
		t.Fatal("Tab wrote user files")
	}

	for _, path := range []string{"plugins/demo/skills/fix/SKILL.md", "plugins/another/skills/fix/SKILL.md", "skills/local/SKILL.md", "mcp.yaml", "custom.yaml"} {
		file := filepath.Join(paths.config, path)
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
	check("fast", "--config", filepath.Join(paths.config, "custom.yaml"), "--model", "fa")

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

	paths.project = t.TempDir()

	check("", "--session", "")
}

func TestBashScript(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "tk"), []byte(`#!/bin/bash
[[ $1 == completion && $2 == --words ]] || exit 1
case "$3:$4" in
 '--model:op') echo openai/model;;
 '--skill:demo:f') echo demo:fix;;
 'sk:') echo skills;;
esac
`), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(home, "my config.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("bash", "--noprofile", "--norc", "-c", bashCompletion+`
set -e
check(){ local want=$1;shift;COMP_WORDS=(tk "$@");COMP_CWORD=$#;_tk_complete;[[ ${COMPREPLY[0]} == "$want" ]]; }
check skills sk
check openai/model --model = op
check fix --skill demo : f
check 'my config.yaml' --config my
`)
	cmd.Env = []string{"HOME=" + home, "PATH=" + home + ":/usr/bin:/bin"}

	cmd.Dir = home
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
}

func TestRootAndTreeContract(t *testing.T) {
	paths := appPaths{}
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
		cmd, service := paths.completionState(tc.words)
		if cmd == nil || cmd.Name != tc.command || service != tc.service || !slices.Equal(cmd.Args().Slice(), tc.args) {
			t.Fatal(tc, service)
		}
	}

	cmd, _ := paths.completionState([]string{"--skill", "a,b", "--skill", "second"})
	if cmd == nil || !slices.Equal(cmd.StringSlice("skill"), []string{"a,b", "second"}) {
		t.Fatal("repeated skill semantics changed")
	}
}
