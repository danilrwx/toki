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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/agent"
)

func TestPrint(t *testing.T) {
	for _, mode := range []string{"bash", "limit", "invalid", "http", "truncated"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("TEST_KEY", "fixture")
			t.Chdir(t.TempDir())

			if err := os.WriteFile(filepath.Join(home, "AGENTS.md"), []byte("home instructions"), 0o600); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile("AGENTS.md", []byte("project instructions"), 0o600); err != nil {
				t.Fatal(err)
			}

			dir := filepath.Join(home, ".config", "toki")
			for _, name := range []string{"chosen", "unused"} {
				path := filepath.Join(dir, "skills", name)
				if name == "chosen" {
					path = filepath.Join(home, ".skills", name)
				}

				if err := os.MkdirAll(path, 0o700); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte(name+" instructions"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Model    string
					Messages []struct {
						Role, Content string
						ID            string `json:"tool_call_id"`
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}

				if mode == "http" {
					w.WriteHeader(401)
					return
				}

				if r.Header.Get("Authorization") != "Bearer fixture" || req.Model != "mock" || len(req.Messages) < 2 {
					t.Error("bad request")
					return
				}

				system := req.Messages[0].Content
				if !strings.Contains(system, "home instructions") || !strings.Contains(system, "project instructions") ||
					!strings.Contains(system, "chosen instructions") || strings.Contains(system, "unused instructions") || !strings.Contains(req.Messages[1].Content, "sample") {
					t.Error("bad context")
				}

				last := req.Messages[len(req.Messages)-1]
				if last.Role == "tool" {
					if last.ID != "a" || mode == "bash" && last.Content != "exit 0\n42\n" || mode == "limit" && !strings.Contains(last.Content, "output limited") {
						t.Errorf("bad tool response %.60q", last.Content)
					}

					fmt.Fprintln(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"done"}}]}`)

					return
				}

				reason, name, command := "tool_calls", "bash", `test -z "$TEST_KEY" && echo 42`

				switch mode {
				case "invalid":
					name = "unknown"
				case "limit":
					command = "yes hi"
				case "truncated":
					reason = "length"
				}

				args, err := json.Marshal(map[string]string{"command": command})
				if err != nil {
					t.Error(err)
					return
				}

				fmt.Fprintf(w, `{"choices":[{"finish_reason":%q,"message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":%q,"arguments":%q}}]}}]}`, reason, name, args)
			}))
			defer server.Close()

			cfg := fmt.Sprintf(`{"models":{"work":{"url":%q,"key_env":"TEST_KEY","id":"mock"}}}`, server.URL)
			if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o600); err != nil {
				t.Fatal(err)
			}

			input, err := os.CreateTemp(home, "stdin")
			if err != nil {
				t.Fatal(err)
			}

			defer func() { _ = input.Close() }()

			if _, err := input.WriteAt([]byte("sample"), 0); err != nil {
				t.Fatal(err)
			}

			var out, log bytes.Buffer

			err = Run(t.Context(), []string{"-p", "--model", "work", "--skill", "chosen", "inspect"}, "dev", input, &out, &log)
			if mode == "bash" || mode == "limit" {
				if err != nil || out.String() != "done\n" || !strings.HasPrefix(log.String(), "$ ") {
					t.Fatal(err, out.String(), log.String())
				}
			} else if err == nil || out.Len() != 0 || log.Len() != 0 {
				t.Fatal("failed request executed a tool or returned success")
			}
		})
	}
}

func TestFirstRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("FLANT_API_KEY", "not-for-disk")

	path := filepath.Join(home, ".config", "toki", "config.yaml")

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = in.Close() }()

	var out, log bytes.Buffer
	if err := Run(t.Context(), []string{"--help"}, "dev", in, &out, &log); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("help created a config")
	}

	out.Reset()

	for _, args := range [][]string{{"-p", "hello"}, {"--config", filepath.Join(home, "other", "config.yaml"), "-p", "hello"}} {
		if len(args) > 2 {
			path = args[1]
		}

		err := Run(t.Context(), args, "dev", in, &out, &log)
		if err == nil || !strings.Contains(err.Error(), "created "+path) || out.Len() != 0 {
			t.Fatal(err, out.String())
		}

		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatal(info, err)
		}

		data, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(data, exampleConfig) || bytes.Contains(data, []byte("not-for-disk")) {
			t.Fatal("bad template", err)
		}

		if _, _, err := loadModel(path, ""); err == nil || !strings.Contains(err.Error(), "YOUR_MODEL_ID") {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte("invalid"), 0o600); err != nil {
			t.Fatal(err)
		}

		if _, _, err := loadModel(path, ""); err == nil {
			t.Fatal("accepted invalid config")
		}

		data, err = os.ReadFile(path)
		if err != nil || string(data) != "invalid" {
			t.Fatal("existing config changed")
		}
	}
}

func TestResume(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TEST_KEY", "fixture-secret")
	t.Chdir(home)

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = in.Close() }()

	var out, log bytes.Buffer

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}

		m := req.Messages
		switch m[len(m)-1].Content {
		case "first":
			fmt.Fprintln(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo run >> count; for i in {1..100}; do echo line long enough; done\"}"}}]}}]}`)
			return
		case "failure":
			w.WriteHeader(500)
			return
		case "next":
			if len(m) != 6 || m[1].Content != "first" || m[3].Role != "tool" || !strings.Contains(m[3].Content, "$TOKI_OUTPUT/") || m[4].Content != "answer" {
				t.Errorf("missing history: %v", m)
			}
		case "again":
			if len(m) != 8 || m[5].Content != "next" {
				t.Error("continuation not saved")
			}
		case "new":
			if len(m) != 2 {
				t.Error("new chat reused history")
			}
		case "latest":
			if len(m) != 4 || m[1].Content != "new" {
				t.Error("wrong session")
			}
		}

		fmt.Fprintln(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"answer"}}]}`)
	}))
	defer server.Close()

	cfg := fmt.Sprintf(`{"models":{"work":{"url":%q,"key_env":"TEST_KEY","id":"mock"},"other":{"url":%q,"key_env":"TEST_KEY","id":"mock"}}}`, server.URL, server.URL+"/other")

	config := filepath.Join(home, "test config.json")
	if err := os.WriteFile(config, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) error {
		out.Reset()
		log.Reset()

		return Run(t.Context(), append([]string{"--config", config}, args...), "dev", in, &out, &log)
	}
	if err := run("-p", "--model", "work", "first"); err != nil {
		t.Fatal(err)
	}

	if err := run("-r"); err != nil || !strings.Contains(log.String(), "first\nanswer") || out.Len() != 0 {
		t.Fatal(err, log.String())
	}

	first, err := agent.OpenSessionAt(home, ".", true)
	if err != nil {
		t.Fatal(err)
	}

	firstID := first.ID()
	first.Close()

	if err := run("-r", "--model", "other", "-p", "wrong"); err == nil {
		t.Fatal("sent to different endpoint")
	}

	if err := run("-r", "-p", "failure"); err == nil {
		t.Fatal("expected failure")
	}

	for _, args := range [][]string{{"-r", "-p", "next"}, {"--continue", "-p", "again"}, {"--model", "work", "-p", "new"}, {"-c", "-p", "latest"}} {
		if err := run(args...); err != nil || out.String() != "answer\n" {
			t.Fatal(err, out.String())
		}
	}

	if err := run("--session", firstID); err != nil || !strings.Contains(log.String(), "again\nanswer") {
		t.Fatal(err, log.String())
	}

	want := "\nChat saved. To continue, run:\n" + os.Args[0] + " --session " + firstID + " --config '" + config + "'\n"
	if !strings.HasSuffix(log.String(), want) {
		t.Fatalf("output = %q, want suffix %q", log.String(), want)
	}

	if err := run("-r"); err != nil || !strings.Contains(log.String(), "again\nanswer") {
		t.Fatal("-r did not follow --session", err, log.String())
	}

	if err := run("--session", "../"+firstID); err == nil {
		t.Fatal("accepted path")
	}

	if err := run("--session", firstID, "-r"); err == nil {
		t.Fatal("ambiguous selection")
	}

	if data, err := os.ReadFile("count"); err != nil || string(data) != "run\n" {
		t.Fatal("command replayed", err)
	}

	paths, err := filepath.Glob(filepath.Join(home, ".local/share/toki/sessions/*/*/session.json"))
	if err != nil || len(paths) != 2 {
		t.Fatal(paths, err)
	}

	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil || bytes.Contains(data, []byte("fixture-secret")) {
			t.Fatal("credential in session", err)
		}

		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatal(info, err)
		}
	}

	t.Chdir(t.TempDir())

	if err := run("--resume", "-p", "next"); err == nil || !strings.Contains(err.Error(), "no saved session") {
		t.Fatal(err)
	}
}

func TestYAMLConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")

	data := strings.Replace(string(exampleConfig), "YOUR_MODEL_ID", "fixture # comment", 1)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	model, alias, err := loadModel(path, "")
	if err != nil || alias != "work" || model.ID != "fixture" || model.KeyEnv != "FLANT_API_KEY" || model.URL == "" {
		t.Fatal(model, alias, err)
	}

	for _, extra := range []string{"unknown: true\n", "---\ndefault: other\n", "default: other\n"} {
		if err := os.WriteFile(path, []byte(data+extra), 0o600); err != nil {
			t.Fatal(err)
		}

		if _, _, err := loadModel(path, ""); err == nil {
			t.Fatal("accepted", extra)
		}
	}
}

func loadModel(path, alias string) (agent.Model, string, error) {
	cfg, err := readConfig(path)
	if err != nil {
		return agent.Model{}, "", err
	}

	return cfg.selectModel(alias)
}

func TestBashConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	read := func(value string) (configFile, error) {
		t.Helper()

		if err := os.WriteFile(path, []byte("bash: "+value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		return readConfig(path)
	}

	cfg, err := read(`{inherit: all, deny: ['*_TOKEN', 'AWS_*']}`)
	if err != nil || cfg.Bash.Inherit != "all" || len(cfg.Bash.Deny) != 2 {
		t.Fatal(err)
	}

	for _, bad := range []string{`{inherit: everything}`, `{inherit: all, deny: ['A*B']}`, `{allow: ['X=value']}`, `{inherit: all, denny: [HOME]}`} {
		if _, err := read(bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestGlobalCacheConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, value := range []string{"retention: invalid", "after: 1s", "warn_after: -1s", "retention: auto, keepalive: false, after: 3m, warn_after: 0s"} {
		if err := os.WriteFile(path, []byte("cache: {"+value+"}\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		cfg, err := readConfig(path)
		if strings.Contains(value, "auto") {
			if err != nil || cfg.Cache.Keepalive == nil || *cfg.Cache.Keepalive || cfg.Cache.After.String() != "3m0s" {
				t.Fatal(cfg.Cache, err)
			}
		} else if err == nil {
			t.Fatal("accepted", value)
		}
	}
}

func TestBrowserOpener(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("BROWSER", "")
	t.Setenv("CAPTURE", dir+"/args")

	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(dir+"/"+name, []byte("#!/bin/sh\n[ \"$#\" = 1 ] && printf '%s' \"$1\" > \"$CAPTURE\"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	const link = "https://fixture.invalid/authorize?redirect_uri=http%3A%2F%2F127.0.0.1%3A1234%2Fauth%2Fcallback&state=mock"
	openBrowser(t.Context(), link)

	data, err := os.ReadFile(dir + "/args")
	if err != nil || string(data) != link {
		t.Fatal("opener lost redirect_uri")
	}
}

func TestContextBudgetYAML(t *testing.T) {
	for _, tc := range []struct{ value, want string }{{"", "auto"}, {"0", "off"}, {"auto", "auto"}, {"off", "off"}, {"12345", "12345"}, {"-1", "invalid"}, {"bad", "invalid"}} {
		path := filepath.Join(t.TempDir(), "config.yaml")

		config := "{}"
		if tc.value != "" {
			config = "context: {budget: " + tc.value + "}\n"
		}

		if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}

		cfg, err := readConfig(path)
		if (err != nil) != (tc.want == "invalid") || err == nil && cfg.Context.Budget.String() != tc.want {
			t.Error(tc, err, cfg.Context.Budget)
		}
	}
}

func TestCommandAndPromptRouting(t *testing.T) {
	home := t.TempDir()
	paths := appPaths{home: home, project: home, config: home, cache: home}

	var prompts []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) < 2 {
			t.Error("invalid request", err)
			return
		}

		prompts = append(prompts, req.Messages[len(req.Messages)-1].Content)
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"answer"}}]}`)
	}))
	defer srv.Close()

	cfg := filepath.Join(home, "fixture.yaml")
	if err := os.WriteFile(cfg, []byte("default: fixture/test\nproviders: {fixture: {base_url: "+srv.URL+", auth: none, models: {test: {}}}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()

	for _, args := range [][]string{{"-p", "login"}, {"--", "login"}, {"-print", "sessions"}, {"--print=true", "config"}} {
		var out, log bytes.Buffer
		if err := paths.run(t.Context(), append([]string{"--config", cfg}, args...), "dev", in, &out, &log); err != nil || !strings.Contains(out.String(), "answer") {
			t.Fatal(args, err, out.String(), log.String())
		}
	}

	if strings.Join(prompts, ",") != "login,login,sessions,config" {
		t.Fatal(prompts)
	}

	var out, log bytes.Buffer
	if err := paths.run(t.Context(), []string{"--config", cfg, "config", "validate"}, "dev", nil, &out, &log); err != nil || !strings.Contains(out.String(), "Configuration valid") {
		t.Fatal(err, out.String())
	}

	out.Reset()

	if err := paths.run(t.Context(), []string{"--not-a-flag"}, "dev", nil, &out, &log); err == nil || out.Len() != 0 {
		t.Fatal("usage error wrote to stdout", err, out.String())
	}

	out.Reset()

	if err := paths.run(t.Context(), []string{"--version"}, "dev", nil, &out, &log); err != nil || out.String() != "tk dev\n" {
		t.Fatal(err, out.String())
	}
}
