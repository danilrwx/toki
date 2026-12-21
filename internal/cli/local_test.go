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
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
)

func TestLocalCommands(t *testing.T) {
	root := t.TempDir()
	paths := appPaths{config.Paths{Home: root, Project: root, Config: filepath.Join(root, "config"), Cache: root}}

	run := func(args ...string) (string, error) {
		t.Helper()

		var out bytes.Buffer

		err := paths.run(t.Context(), args, "dev", nil, &out, io.Discard)

		return out.String(), err
	}
	if _, err := run("config", "validate"); err == nil {
		t.Fatal("validated missing configuration")
	}

	if _, err := run("doctor"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(paths.Config); !os.IsNotExist(err) {
		t.Fatal("inspection wrote configuration")
	}

	var requests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)

		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"answer"}}],"usage":{"prompt_tokens":12,"completion_tokens":2}}`)
	}))
	defer server.Close()

	if err := os.Mkdir(paths.Config, 0o700); err != nil {
		t.Fatal(err)
	}

	raw := "providers: {fixture: {base_url: " + server.URL + ", auth: none}}\nmcp: ignored\n"

	file := filepath.Join(paths.Config, "config.yaml")
	if err := os.WriteFile(file, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := run("config", "validate"); err == nil {
		t.Fatal("accepted unknown field")
	}

	if err := os.WriteFile(file, []byte(strings.TrimSuffix(raw, "mcp: ignored\n")), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"doctor"}, {"config", "show"}, {"config", "validate"}, {"whoami"}, {"sessions", "list"}, {"usage", "--json"}, {"mcp", "login", "--help"}} {
		if output, err := run(args...); err != nil || strings.Contains(output, server.URL) {
			t.Fatal(args, output, err)
		}
	}

	if requests.Load() != 0 {
		t.Fatal("inspection made a provider request")
	}

	base, err := agent.OpenSessionAt(root, root, false)
	if err != nil {
		t.Fatal(err)
	}

	a, err := base.Start(agent.Model{ID: "test", URL: server.URL, NoAuth: true}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()

	if _, err := a.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}

	for _, period := range []string{"today", "week", "month", "all"} {
		report, err := run("usage", "--period", period, "--all-projects", "--json")
		if err != nil || !strings.Contains(report, `"sessions":1`) || !strings.Contains(report, `"projects":1`) {
			t.Fatal(period, err, report)
		}
	}

	id := base.ID()
	if _, err := run("sessions", "remove", id); err == nil {
		t.Fatal("removed a locked chat")
	}

	base.Close()

	if output, err := run("sessions", "--json", "export", id); err != nil || !strings.Contains(output, `"kind":"Assistant","text":"answer"`) {
		t.Fatal(output, err)
	}

	if output, err := run("usage", "--json"); err != nil || !strings.Contains(output, `"Input":12`) {
		t.Fatal(output, err)
	}

	if _, err := run("sessions", "prune", "--older-than", "1ns"); err != nil || !base.Saved() {
		t.Fatal("dry run deleted session", err)
	}

	paths.Project = t.TempDir()
	if _, err := run("sessions", "remove", id); err == nil || !base.Saved() {
		t.Fatal("removed another project's session")
	}

	paths.Project = root

	if _, err := run("sessions", "prune", "--older-than", "1ns", "--apply"); err != nil || base.Saved() {
		t.Fatal("prune did not remove session", err)
	}
}

func TestImportConversation(t *testing.T) {
	root := t.TempDir()

	paths := appPaths{config.Paths{Home: root, Project: root, Config: root, Cache: root}}
	run := func(args ...string) (string, error) {
		t.Helper()

		var out bytes.Buffer

		err := paths.run(t.Context(), args, "dev", nil, &out, io.Discard)

		return out.String(), err
	}

	file := filepath.Join(root, "input.jsonl")
	for _, tc := range []struct{ source, data string }{
		{"codex", `{"type":"session_meta","payload":{"cwd":"` + root + `"}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hidden"}]}}
{"type":"event_msg","payload":{"type":"user_message","message":"hello"}}
{"type":"event_msg","payload":{"type":"exec_command_end","message":"hidden"}}
{"type":"event_msg","payload":{"type":"agent_message","message":"Привет"}}`},
		{"claude", `{"type":"user","cwd":"` + root + `","message":{"role":"user","content":"hello"}}
{"type":"user","isMeta":true,"message":{"role":"user","content":"hidden"}}
{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":"hidden"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"},{"type":"tool_use","name":"hidden"},{"type":"text","text":"Привет"}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"hidden"}]}}`},
	} {
		if err := os.WriteFile(file, []byte(tc.data), 0o600); err != nil {
			t.Fatal(err)
		}

		id, err := paths.importFile(t.Context(), tc.source, file, make(importedChats))
		if err != nil {
			t.Fatal(err)
		}

		text, err := run("sessions", "export", id)
		if err != nil || text != "### User\n\nhello\n\n### Assistant\n\nПривет\n\n" {
			t.Fatal(err, text)
		}

		base, err := agent.OpenSessionAt(root, root, false)
		if err != nil {
			t.Fatal(err)
		}

		s, err := base.OpenSaved(id)
		if err != nil {
			t.Fatal(err)
		}

		if !s.NeedsImportModel() {
			t.Fatal("import already bound")
		}

		if err := s.BindImport(agent.Model{ID: "demo", URL: "https://example.test"}, "main"); err != nil {
			t.Fatal(err)
		}

		if _, err = s.Start(agent.Model{ID: "demo", URL: "https://other.test"}, "main", nil, ""); err == nil {
			t.Fatal("wrong endpoint allowed")
		}

		if _, err = s.Start(agent.Model{ID: "demo", URL: "https://example.test"}, "main", nil, ""); err != nil {
			t.Fatal(err)
		}

		s.Close()

		if err := os.WriteFile(file, []byte(tc.data+"\n{"), 0o600); err != nil {
			t.Fatal(err)
		}

		if _, err := paths.importFile(t.Context(), tc.source, file, make(importedChats)); err == nil {
			t.Fatal("partial import")
		}
	}

	list, err := run("sessions", "list")
	if err != nil || strings.Count(list, "chat-") != 2 {
		t.Fatal(err, list)
	}

	if _, err := run("export"); err == nil {
		t.Fatal("import selected a chat")
	}
}

func TestImportSources(t *testing.T) {
	for _, key := range []string{"PI_CODING_AGENT_DIR", "CLAUDE_CONFIG_DIR", "CODEX_HOME"} {
		t.Setenv(key, "")
	}

	root := t.TempDir()
	paths := appPaths{config.Paths{Home: root, Project: root, Config: root, Cache: root}}
	write := func(name, content string) {
		t.Helper()

		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	a, b := t.TempDir(), t.TempDir()
	write(".codex/sessions/2026/01/rollout.jsonl", `{"type":"session_meta","payload":{"cwd":"`+a+`"}}
{"type":"event_msg","payload":{"type":"user_message","message":"first project"}}`)
	write(".codex/sessions/missing.jsonl", `{"type":"event_msg","payload":{"type":"user_message","message":"no project"}}`)

	claude := `{"type":"user","cwd":"` + b + `","message":{"role":"user","content":"second project"}}`
	write(".claude/projects/example/file.jsonl", claude)
	write(".claude/projects/example/subagents/nested.jsonl", claude)
	write(".claude/projects/example/broken.jsonl", claude+"\n{")

	pi := t.TempDir()
	data := `{"type":"session","version":3,"id":"example","cwd":"` + pi + `"}
{"type":"message","message":{"role":"user","content":[{"type":"text","text":"pi question"}]}}
{"type":"message","message":{"role":"toolResult","content":[{"type":"text","text":"hidden"}]}}
{"type":"message","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"pi answer"}]}}`
	file := ".pi/agent/sessions/--project--/example.jsonl"
	write(file, data)
	write(".pi/agent/sessions/invalid.jsonl", "{")

	for _, source := range []string{"pi", "claude", "codex"} {
		for _, want := range []string{"1 imported, 0 already imported, 1 skipped", "0 imported, 1 already imported, 1 skipped"} {
			var out bytes.Buffer
			if err := paths.run(t.Context(), []string{"import", source}, "dev", nil, &out, io.Discard); err != nil || out.String() != source+": "+want+"\n" {
				t.Fatal(err, out.String())
			}
		}
	}

	if raw, err := os.ReadFile(filepath.Join(root, file)); err != nil || string(raw) != data {
		t.Fatal("Pi source changed")
	}

	for dir, title := range map[string]string{a: "first project", b: "second project", pi: "pi question", root: ""} {
		base, err := agent.OpenSessionAt(root, dir, false)
		if err != nil {
			t.Fatal(err)
		}

		list, err := base.List()
		if err != nil || title == "" && len(list) != 0 || title != "" && (len(list) != 1 || list[0].Title != title) {
			t.Fatal(dir, list, err)
		}

		if dir == pi {
			var out bytes.Buffer

			paths.Project = pi
			if err := paths.sessions("export", list[0].ID, false, false, 0, &out); err != nil || !strings.Contains(out.String(), "pi answer") || strings.Contains(out.String(), "hidden") {
				t.Fatal(err, out.String())
			}
		}
	}
}

func TestImportProjectMapping(t *testing.T) {
	root := t.TempDir()
	paths := appPaths{config.Paths{Home: root, Project: root, Config: root, Cache: root}}
	write := func(name, content string) {
		t.Helper()

		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repo := filepath.Join(root, "repo")
	nested, tree := filepath.Join(repo, "feature"), filepath.Join(root, "repo-feature")
	write(filepath.Join(nested, "file"), "")
	write(filepath.Join(tree, ".git"), "gitdir: ../repo/.git/worktrees/feature")

	link := filepath.Join(root, "link")
	if err := os.Symlink(nested, link); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PI_CODING_AGENT_DIR", root)
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))

	pi := `{"type":"session","id":"pi-id","cwd":"` + link + `"}
{"type":"message","message":{"role":"user","content":"pi"}}`
	write(filepath.Join(root, "sessions/--repo-feature--/one.jsonl"), pi)
	write(filepath.Join(root, "sessions/--repo-feature--/renamed.jsonl"), pi)
	write(filepath.Join(root, "projects/-repo-feature/sessions-index.json"), `{"entries":[{"sessionId":"other","projectPath":"`+repo+`"},{"sessionId":"claude-id","projectPath":"`+tree+`"}]}`)
	write(filepath.Join(root, "projects/-repo-feature/claude-id.jsonl"), `{"type":"user","sessionId":"claude-id","message":{"role":"user","content":"claude"}}`)
	write(filepath.Join(root, "projects/-repo-feature/unknown.jsonl"), `{"type":"user","message":{"role":"user","content":"unknown"}}`)

	turn := `{"type":"turn_context","payload":{"cwd":"` + tree + `"}}
{"type":"event_msg","payload":{"type":"user_message","message":"codex"}}`
	write(filepath.Join(root, "codex/sessions/one.jsonl"), `{"type":"session_meta","payload":{"id":"one","cwd":"`+repo+`"}}`+"\n"+turn)
	write(filepath.Join(root, "codex/sessions/two.jsonl"), turn)

	for _, source := range []string{"pi", "claude", "codex"} {
		if err := paths.importChats(t.Context(), source, io.Discard); err != nil {
			t.Fatal(err)
		}
	}

	for dir, n := range map[string]int{root: 0, repo: 1, nested: 1, link: 1, tree: 2} {
		s, err := agent.OpenSessionAt(root, dir, false)
		if err != nil {
			t.Fatal(err)
		}

		list, err := s.List()
		if err != nil || len(list) != n {
			t.Fatal(dir, list, err)
		}
	}
}
