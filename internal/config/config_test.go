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

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/agent"
)

func TestYAMLConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")

	data := strings.Replace(exampleConfig, "YOUR_MODEL_ID", "fixture # comment", 1)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	model, alias, err := loadModel(path, "")
	if err != nil || alias != "work" || model.ID != "fixture" || model.KeyEnv != "WORK_API_KEY" || model.URL != "https://api.example.invalid/v1/chat/completions" {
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
	cfg, err := (Paths{}).Read(path)
	if err != nil {
		return agent.Model{}, "", err
	}

	return cfg.SelectModel(alias)
}

func TestBashConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	read := func(value string) (File, error) {
		t.Helper()

		if err := os.WriteFile(path, []byte("bash: "+value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		return (Paths{}).Read(path)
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

		cfg, err := (Paths{}).Read(path)
		if strings.Contains(value, "auto") {
			if err != nil || cfg.Cache.Keepalive == nil || *cfg.Cache.Keepalive || cfg.Cache.After.String() != "3m0s" {
				t.Fatal(cfg.Cache, err)
			}
		} else if err == nil {
			t.Fatal("accepted", value)
		}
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

		cfg, err := (Paths{}).Read(path)
		if (err != nil) != (tc.want == "invalid") || err == nil && cfg.Context.Budget.String() != tc.want {
			t.Error(tc, err, cfg.Context.Budget)
		}
	}
}

func TestProviderValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")

	const base = "providers:\n  p:\n    base_url: https://example.test/v1\n    key_env: API_KEY\n"
	for _, extra := range []string{"    auth: none", "    api: unknown", "    typo: true", "    models: {m: {url: https://another.test}}", "aliases: {a: missing/m}", "aliases: {a: b, b: p/m}", "aliases: {a: p/m}\nmodels: {a: {id: x}}", "models: {p/x: {id: x}}"} {
		if err := os.WriteFile(path, []byte(base+extra), 0o600); err != nil {
			t.Fatal(err)
		}

		if _, err := (Paths{}).Read(path); err == nil {
			t.Errorf("accepted %s", extra)
		}
	}

	for _, url := range []string{"http://example.test", "https://user:pass@example.test", "https://example.test/?q=1", "https://example.test/#secret"} {
		p := Provider{BaseURL: url, KeyEnv: "KEY"}
		if p.validate() == nil {
			t.Errorf("accepted %s", url)
		}
	}
}

func TestPresetOverrides(t *testing.T) {
	cfg := File{Providers: map[string]Provider{"groq": {BaseURL: "https://example.test", KeyEnv: "MY_GROQ_KEY"}}, Models: map[string]agent.Model{"openai/legacy": {ID: "legacy"}}}
	if err := cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	if _, ok := cfg.Providers["openai"]; ok {
		t.Fatal("builtin shadowed legacy namespace")
	}

	m, _, err := cfg.SelectModel("groq/custom")
	if err != nil || m.URL != "https://example.test/chat/completions" || m.KeyEnv != "MY_GROQ_KEY" || cfg.Providers["groq"].Discovery {
		t.Fatal(m, err)
	}
}

func TestUnsafeOAuthProfiles(t *testing.T) {
	for _, p := range []Provider{{Auth: "chatgpt", BaseURL: "https://example.test"}, {Auth: "chatgpt", Discovery: true}, {Auth: "chatgpt", KeyEnv: "TEST"}, {Auth: "chatgpt", API: "openai-chat-completions"}} {
		if p.validate() == nil {
			t.Fatal("accepted unsafe OAuth profile")
		}
	}
}

// Fields set by startup or discovery must not become YAML options when exported.
func TestRuntimeFieldsAreNotConfigurable(t *testing.T) {
	for _, raw := range []string{"version: fake", "nocolor: true", "path: other", "paths: {home: other}", "servers: {}", "providers: {work: {base_url: https://example.test, auth: none, starters: [unexpected]}}"} {
		if _, err := (File{}).decode("fixture", []byte(raw)); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("expected unknown field for %q, got %v", raw, err)
		}
	}
}

func TestOpenAIProfilesStaySeparate(t *testing.T) {
	cfg := File{Paths: Paths{Config: t.TempDir()}}
	if err := cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		profile, endpoint, label string
		chatGPT                  bool
	}{
		{"openai", "https://api.openai.com/v1/responses", "OpenAI", true},
		{"openai-api", "https://api.openai.com/v1/responses", "OpenAI", false},
		{"openai-codex", "https://chatgpt.com/backend-api/codex/responses", "OpenAI Codex", true},
	} {
		m, _, err := cfg.SelectModel(tc.profile + "/gpt-6.3-astra")
		if err != nil || m.URL != tc.endpoint || m.ChatGPT != tc.chatGPT || !m.Responses || cfg.Providers[tc.profile].DisplayName(tc.profile) != tc.label {
			t.Fatal(m, err)
		}
	}

	for _, p := range []Provider{{Auth: "codex", BaseURL: "https://example.test"}, {Auth: "codex", KeyEnv: "KEY"}, {Auth: "codex", Discovery: true}, {BaseURL: "https://chatgpt.com/backend-api/codex", KeyEnv: "KEY"}} {
		if p.validate() == nil {
			t.Fatal("accepted unsafe Codex profile")
		}
	}
}

func TestDefaultBashWithModelKeys(t *testing.T) {
	cfg, err := (File{}).decode("fixture", []byte(`models:
  legacy: {id: mock, url: 'https://example.test', key_env: LEGACY_KEY}
providers:
  other: {base_url: 'https://example.test', key_env: OTHER_KEY}
bash: {allow: ['*_KEY'], deny: [PRIVATE]}
`))
	if err != nil {
		t.Fatal(err)
	}

	b := cfg.AgentSettings("legacy").Bash
	if b.Inherit != "all" || !b.ModelKeys["OTHER_KEY"] || !b.ModelKeys["LEGACY_KEY"] || !b.ModelKeys["OPENAI_API_KEY"] {
		t.Fatal("wrong default inheritance or missing key exclusion")
	}
}

func TestSkillCommandBinding(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.yaml")

	data := exampleConfig + "\nskills:\n  command: true\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := (Paths{}).Read(path)
	if err != nil {
		t.Fatal(err)
	}

	load := func([]string) (string, error) { return "", nil }

	tool, command := cfg.BindSkills(home, load)
	if !command || tool || cfg.Bash.SkillCommand == nil || cfg.LoadSkills != nil {
		t.Fatal("command binding")
	}

	cfg.Skills.Command = new(bool)
	_, command = cfg.BindSkills(home, load)

	if command || cfg.Bash.SkillCommand != nil {
		t.Fatal("stale command")
	}

	if err := os.WriteFile(path, []byte(data+"  tool: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := (Paths{}).Read(path); err == nil || !strings.Contains(err.Error(), "skills.command") {
		t.Fatal(err)
	}
}

func TestSkillModes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, tc := range []struct {
		yaml          string
		tool, command bool
	}{{"", false, true}, {"\nskills:\n  command: false\n", false, false}, {"\nskills:\n  tool: true\n", true, false}} {
		if err := os.WriteFile(path, []byte(exampleConfig+tc.yaml), 0o600); err != nil {
			t.Fatal(err)
		}

		cfg, err := (Paths{}).Read(path)
		if err != nil {
			t.Fatal(err)
		}

		tool, command := cfg.BindSkills("skills", func([]string) (string, error) { return "", nil })
		if tool != tc.tool || command != tc.command {
			t.Fatalf("%q: tool=%v command=%v", tc.yaml, tool, command)
		}
	}
}

func TestComposerBindings(t *testing.T) {
	cfg, err := (File{}).decode("test", []byte(`ui:
  queue_ctrl_enter: false
  queue_ctrl_q: false
  queue_alt_enter: true
  keybindings: {ctrl_q: send_or_steer}
`))
	if err != nil || cfg.KeyAction("ctrl_enter") != Newline || cfg.KeyAction("ctrl_q") != SendOrSteer || cfg.KeyAction("alt_enter") != Queue {
		t.Fatal("legacy bindings or override ignored", err)
	}

	for _, bad := range []string{"ctrl_enterr: newline", "enter: send", "enter: newline, ctrl_enter: disabled"} {
		if _, err := (File{}).decode("test", []byte("ui: {keybindings: {"+bad+"}}")); err == nil || !strings.Contains(err.Error(), "ui.keybindings") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestSaveKeybindingKeepsOtherEdits(t *testing.T) {
	for _, raw := range []string{"ui:\n  keybindings:\n    enter: newline # keep\n", `{"ui":{"keybindings":{"enter":"newline"}}}`} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := (File{Path: path}).SaveSetting("ui.keybindings", "alt_enter", SendOrSteer); err != nil {
			t.Fatal(err)
		}

		got, err := (Paths{}).Inspect(path)
		if err != nil || got.KeyAction("enter") != Newline || got.KeyAction("alt_enter") != SendOrSteer {
			t.Fatal("lost another shortcut", err)
		}
	}
}

func TestScrollLines(t *testing.T) {
	cfg, err := (File{}).decode("fixture", []byte("{}"))
	if err != nil || cfg.UI.ScrollLines != 3 {
		t.Fatalf("default scroll lines = %d, err = %v", cfg.UI.ScrollLines, err)
	}

	for _, n := range []string{"-1", "0", "11"} {
		if _, err := (File{}).decode("fixture", []byte("ui: {scroll_lines: "+n+"}")); err == nil || !strings.Contains(err.Error(), "ui.scroll_lines") {
			t.Fatalf("scroll_lines %s: %v", n, err)
		}
	}
}
