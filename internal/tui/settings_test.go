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
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/config"
)

func TestSettingsMenu(t *testing.T) {
	c := testChat(t)
	c.Update(tea.WindowSizeMsg{Width: 80, Height: 26})

	press := func(key tea.KeyType) tea.Cmd { _, cmd := c.Update(tea.KeyMsg{Type: key}); return cmd }

	c.setInput("/settings")
	press(tea.KeyEnter)

	if c.editor.Value() != settingsPrefix || !strings.Contains(c.View(), "Keyboard") {
		t.Fatal(c.View())
	}

	c.setInput("/settings keep")
	press(tea.KeyEnter)

	if c.editor.Value() != "/settings keepalive " || c.selected != 1 || !strings.Contains(c.View(), "charges") {
		t.Fatal(c.View())
	}

	press(tea.KeyEsc)

	if c.cfg.Cache.Keepalive != nil || c.menu[c.selected].value != "/settings keepalive" {
		t.Fatal("Esc changed setting or lost selection")
	}

	press(tea.KeyEnter)
	press(tea.KeyUp)
	press(tea.KeyEnter)

	if c.cfg.Cache.Keepalive == nil || *c.cfg.Cache.Keepalive || c.cancel != nil {
		t.Fatal("keepalive not applied")
	}

	press(tea.KeyEnter)

	if c.selected != 0 {
		t.Fatal("current value not selected")
	}

	press(tea.KeyEsc)
	press(tea.KeyEsc)

	if c.editor.Value() != "" {
		t.Fatal("settings still open")
	}

	c.setInput("/settings after 10m")
	press(tea.KeyEnter)

	if c.cfg.Cache.After != 10*time.Minute {
		t.Fatal(c.cfg.Cache.After)
	}

	c.setInput("/settings environment none")
	press(tea.KeyEnter)

	if c.cfg.Bash.Inherit != "none" {
		t.Fatal(c.cfg.Bash.Inherit)
	}

	c.setInput("/settings mouse")

	if cmd := press(tea.KeyEnter); cmd == nil || cmd() != tea.DisableMouse() {
		t.Fatal("mouse not disabled")
	}

	c.setInput("/settings bash")
	press(tea.KeyEnter)

	if !c.expanded {
		t.Fatal("bash not expanded")
	}

	c.setInput("/settings model")
	press(tea.KeyEnter)

	if c.editor.Value() != "/settings model " {
		t.Fatal(c.View())
	}
}

func TestKeepaliveDelayLabel(t *testing.T) {
	c := testChat(t)
	c.setInput("/settings after")

	if !strings.Contains(c.View(), "Keepalive delay") || !strings.Contains(c.View(), "auto (4m)") || strings.Contains(c.View(), "inactive") {
		t.Fatal(c.View())
	}

	c.cfg.Cache.Retention = "24h"
	c.cfg.Cache.Keepalive = new(false)
	c.setInput("/settings delay")

	if !strings.Contains(c.View(), "auto (23h)") || !strings.Contains(c.View(), "inactive") {
		t.Fatal(c.View())
	}
}

func TestSettingsPersistAcrossLaunches(t *testing.T) {
	c := testChat(t)
	path := filepath.Join(t.TempDir(), "custom.yaml")
	c.cfg.Path = path

	const original = `# user configuration
models:
  main: {id: model-primary, url: 'https://example.test'}
  other: {id: model-secondary, url: 'https://example.test'}
autonomy: {max_continuations: 2}
context:
  extended: true # input tier
  keep_turns: 3
`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, arg := range []string{"autonomy persistent", "extended off", "mouse", "bash", "environment none", "discovery names", "keepalive off", "after 10m", "budget 64000", "action hybrid", "effort high", "model other"} {
		c.setInput(settingsPrefix + arg)
		c.key(tea.KeyMsg{Type: tea.KeyEnter})
	}

	cfg, err := (config.Paths{}).Inspect(path)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Autonomy.Mode != "persistent" || cfg.Autonomy.MaxContinuations == nil || *cfg.Autonomy.MaxContinuations != 2 {
		t.Fatalf("saved autonomy: %+v", cfg.Autonomy)
	}

	if cfg.Skills.Discovery != "names" || cfg.Context.AllowsExtended() || cfg.Context.KeepTurns != 3 || cfg.Context.Action != "hybrid" || cfg.Context.Budget != 64000 || cfg.UI.Mouse == nil || *cfg.UI.Mouse || !cfg.UI.ShowBash || cfg.Bash.Inherit != "none" || cfg.Cache.KeepaliveEnabled() || cfg.Cache.After != 10*time.Minute {
		t.Fatal(c.View())
	}

	model, _, err := cfg.SelectModel("main")
	if err != nil || model.Reasoning != "high" || cfg.Default != "other" || c.agent.Session().Alias != "main" {
		t.Fatal(err, c.View())
	}

	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "# user configuration") || !strings.Contains(string(data), "# input tier") || strings.Contains(string(data), "providers:") {
		t.Fatal(err, string(data))
	}
}

func TestSettingsDoNotApplyAfterFailedSave(t *testing.T) {
	c := testChat(t)

	const invalid = "context: ["
	if err := os.WriteFile(c.cfg.Path, []byte(invalid), 0o600); err != nil {
		t.Fatal(err)
	}

	c.setInput("/settings extended on")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	data, err := os.ReadFile(c.cfg.Path)
	if err != nil || string(data) != invalid || c.cfg.Context.AllowsExtended() || !strings.Contains(c.View(), "not saved") {
		t.Fatal(err, c.View())
	}
}

func TestSettingsPreserveLegacyJSON(t *testing.T) {
	c := testChat(t)
	c.setInput("/settings extended off")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	data, err := os.ReadFile(c.cfg.Path)
	if err != nil || !json.Valid(data) || !strings.Contains(string(data), `"extended": false`) {
		t.Fatal(err, string(data))
	}
}

func TestSettingsEffortShowsConfiguredDefault(t *testing.T) {
	c := testChat(t)
	enter := tea.KeyMsg{Type: tea.KeyEnter}

	c.setInput("/settings effort low")
	c.key(enter)

	if c.agent.Effort() != "low" || c.agent.Session().Effort != nil {
		t.Fatal("saved effort was not applied as the chat default")
	}

	c.setInput("/effort default")
	c.key(enter)

	if c.agent.Effort() != "" {
		t.Fatal("chat override was not applied")
	}

	c.setInput("/settings effort ")

	if got := c.menu[c.selected].value; got != "/settings effort low" {
		t.Fatal("settings selected the chat override:", got)
	}

	c.key(enter)

	if c.agent.Effort() != "low" || c.agent.Session().Effort != nil {
		t.Fatal("selecting the saved default did not clear the chat override")
	}
}

func TestSettingsEffortPerModel(t *testing.T) {
	c := testChat(t)
	enter := tea.KeyMsg{Type: tea.KeyEnter}

	const document = `models:
  main: {id: model-primary, url: 'https://example.test'}
  other: {id: model-secondary, url: 'https://example.test', efforts: [low]}
  remote: {id: different, url: 'https://elsewhere.test', reasoning_effort: medium}
`
	if err := os.WriteFile(c.cfg.Path, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := (config.Paths{}).Inspect(c.cfg.Path)
	if err != nil {
		t.Fatal(err)
	}

	c.cfg = cfg
	c.setInput("/model other")
	c.key(enter)

	c.setInput("/settings effort ")

	if len(c.menu) != 2 || c.menu[1].value != "/settings effort low" {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyDown})
	c.key(enter)

	if c.agent.Session().Alias != "other" || c.currentEffort() != "low" {
		t.Fatal(c.View())
	}

	c.setInput("/model main")
	c.key(enter)

	if c.agent.Session().Alias != "main" || c.currentEffort() != "default" {
		t.Fatal(c.View())
	}

	cfg, err = (config.Paths{}).Inspect(c.cfg.Path)
	if err != nil || len(cfg.Effort) != 1 || cfg.Effort["other"] != "low" {
		t.Fatal(cfg.Effort, err)
	}

	for alias, want := range map[string]string{"main": "", "other": "low", "remote": "medium"} {
		m, _, err := cfg.SelectModel(alias)
		if err != nil || m.Reasoning != want {
			t.Errorf("select %s: effort %q, want %q; error: %v", alias, m.Reasoning, want, err)
		}
	}
}

func TestSettingsGroups(t *testing.T) {
	c := testChat(t)
	c.Update(tea.WindowSizeMsg{Width: 90, Height: 36})
	c.setInput(settingsPrefix)

	view := c.View()
	if strings.Count(view, "Interface (12)") != 1 || !strings.Contains(view, "Cache (3)") {
		t.Fatal(view)
	}

	c.view.MouseWheelEnabled = true
	click := func(y int) {
		c.mouse(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 5, Y: y})
	}
	click(5)

	if c.selected != 0 {
		t.Fatal("selected heading")
	}

	click(6)

	if c.menu[c.selected].value != "/settings mouse" {
		t.Fatal(c.selected)
	}
}

func TestSettingsPanel(t *testing.T) {
	c := testChat(t)
	c.setInput(settingsPrefix)

	if !strings.Contains(c.View(), "Interface") || !strings.Contains(c.View(), "○ Off") {
		t.Fatal(c.View())
	}

	c.selected = 4
	c.key(tea.KeyMsg{Type: tea.KeySpace})

	if !c.expanded {
		t.Fatal(c.View())
	}

	c.setInput("/settings statusline")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.statuslineEdit == nil {
		t.Fatal(c.View())
	}
}

func TestResumeLastViewedSetting(t *testing.T) {
	c := testChat(t)
	c.setInput("/settings resume")

	if !strings.Contains(c.View(), "Resume last viewed") {
		t.Fatal(c.View())
	}

	if c.cfg.UI.ResumeLastViewed {
		t.Fatal("legacy default")
	}

	for _, want := range []bool{true, false} {
		c.setInput("/settings resume")
		c.key(tea.KeyMsg{Type: tea.KeyEnter})

		saved, err := (config.Paths{}).Inspect(c.cfg.Path)
		if err != nil || saved.UI.ResumeLastViewed != want || c.cfg.UI.ResumeLastViewed != want {
			t.Fatal(err, c.View())
		}
	}
}

func TestSettingsAutonomy(t *testing.T) {
	c := testChat(t)
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }

	c.setInput("/settings autonomy")
	press(tea.KeyEnter)

	if len(c.menu) != 2 || c.menu[c.selected].value != "/settings autonomy persistent" {
		t.Fatal(c.View())
	}

	press(tea.KeyUp)
	press(tea.KeyEnter)

	if c.cfg.Autonomy.Mode != "normal" {
		t.Fatal(c.View())
	}

	press(tea.KeyEnter)

	if c.menu[c.selected].value != "/settings autonomy normal" {
		t.Fatal(c.View())
	}

	c.setInput("/settings autonomy persistent")
	press(tea.KeyEnter)

	if c.cfg.Autonomy.Mode != "persistent" {
		t.Fatal(c.View())
	}
}

func TestScrollLinesSetting(t *testing.T) {
	c := testChat(t)
	c.setInput("/settings scroll_lines ")

	if c.menu[c.selected].value != "/settings scroll_lines 3" {
		t.Fatal(c.View())
	}

	c.setInput("/settings scroll_lines 1")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	saved, err := (config.Paths{}).Inspect(c.cfg.Path)
	if err != nil || saved.UI.ScrollLines != 1 || c.cfg.UI.ScrollLines != 1 {
		t.Fatal(err, c.View())
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEsc})
	c.message("", strings.Repeat("older\n", 50)+"last line")
	c.view.GotoBottom()
	bottom := c.view.YOffset
	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})

	if moved := bottom - c.view.YOffset; moved != 1 {
		t.Fatalf("one wheel event scrolled %d rows, want 1", moved)
	}
}

func TestRecapSetting(t *testing.T) {
	c := testChat(t)

	c.cfg.Recap.Enabled = true
	for _, on := range []bool{false, true} {
		c.setInput("/settings recap " + onOff(on))
		c.Update(tea.KeyMsg{Type: tea.KeyEnter})

		saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
		if err != nil || saved.Recap.Enabled != on || c.cfg.Recap.Enabled != on {
			t.Fatal(err, c.View())
		}
	}
}
