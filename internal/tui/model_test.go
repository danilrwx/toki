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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
)

func TestDiscoveredModelPicker(t *testing.T) {
	m := agent.Model{ID: "vendor/x", URL: "https://example.test"}
	other := m
	other.ID = "vendor/z"
	cfg := config.File{Models: map[string]agent.Model{"fast": m, "work/vendor/z": other}}
	c := testChat(t)
	c.cfg = cfg
	c.agent = agent.New(m, nil, "")

	c.agent.Session().Alias = "fast"
	c.setInput("/model vendor/z")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.agent.Session().Alias != "work/vendor/z" {
		t.Fatal(c.View())
	}
}

func TestAuthPickersUseFlatRows(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	c := testChat(t)
	if err := c.cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	for _, prefix := range []string{"/login ", "/logout "} {
		for _, query := range []string{"", "openai"} {
			c.setInput(prefix + query)

			if len(c.grouped) != 0 || len(c.menu) < 3 {
				t.Fatal(c.View())
			}
		}
	}
}

func TestLoginPicker(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(home)

	c := testChat(t)
	if err := c.cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	c.setInput("/login")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if len(c.menu) < 10 || c.menu[0].value != "/login openai" || !strings.Contains(c.View(), "ChatGPT") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})
	c.setInput("/model openai/test")

	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	defer c.agent.Session().Close()

	if c.agent.Session().Alias != "openai/test" || !c.cfg.Models[c.agent.Session().Alias].ChatGPT {
		t.Fatal(c.View())
	}

	_, err := c.agent.Turn(t.Context(), "task")
	c.Update(result{err: err})

	if err == nil || !strings.Contains(c.content, "/login openai") {
		t.Fatal(err)
	}
}

func TestBuiltinCatalogs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	c := testChat(t)
	if err := c.cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	for _, p := range c.cfg.Providers {
		if p.KeyEnv != "" {
			t.Setenv(p.KeyEnv, "")
		}
	}

	c.cfg.LoadCatalogs()

	if len(c.cfg.Models) != 3 {
		t.Fatal("disconnected presets pollute picker")
	}

	p := c.cfg.Providers["groq"].Profile("groq")
	if err := p.SaveKey("fixture"); err != nil {
		t.Fatal(err)
	}

	c.Update(credentialsChanged{provider: "groq", notice: "saved", login: true})

	if !strings.Contains(c.View(), "groq/openai/gpt-oss-120b") {
		t.Fatal(c.View())
	}

	if err := p.Logout(); err != nil {
		t.Fatal(err)
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})
	c.Update(credentialsChanged{provider: "groq"})

	if len(c.cfg.Models) != 3 {
		t.Fatal("logout left models")
	}

	if err := c.cfg.LoadProvider(t.Context(), "openai", false, io.Discard); err != nil {
		t.Fatal(err)
	}

	c.setInput("/model openai/")

	if c.menu[c.selected].value != "/model openai/gpt-6.3-astra" {
		t.Fatal(c.View())
	}

	m := c.cfg.Models["openai/gpt-6.3-astra"]
	if limit, _ := config.ReferenceWindow(m); !m.ChatGPT || !m.Responses || limit != 872000 {
		t.Fatal(m)
	}

	api, _, err := c.cfg.SelectModel("openai-api/gpt-6.3-astra")
	if err != nil || api.ChatGPT || api.KeyEnv != "OPENAI_API_KEY" {
		t.Fatal("API key and subscription mixed")
	}
}

func TestModelPickerSwitchAndShare(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)
	t.Setenv("HOME", home)

	received := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			data, _ := io.ReadAll(r.Body)
			if !bytes.Contains(data, []byte("first prompt")) {
				t.Error("approved history missing")
			}

			received++
		}

		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":138,"completion_tokens":1}}`)
	}))
	defer server.Close()

	c := testChat(t)
	c.cfg.Models["first"] = agent.Model{Provider: "first", URL: server.URL + "/first", ID: "same-id", NoAuth: true}
	c.cfg.Providers = map[string]config.Provider{"second": {BaseURL: server.URL, Auth: "none"}}

	c.setInput("/model first")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.agent.Session().Alias != "first" {
		t.Fatal(c.status())
	}

	if _, err := c.agent.Turn(t.Context(), "first prompt"); err != nil {
		t.Fatal(err)
	}

	id := c.agent.Session().ID()

	const command = "/model second/same-id"
	c.setInput(command)
	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.modelMenu() || c.agent.Session().Alias != "first" {
		t.Fatal("cancelled choice switched")
	}

	c.setDraft(agent.Input{Text: "unsent draft", Images: []string{"image"}})
	c.key(tea.KeyMsg{Type: tea.KeyCtrlP})
	c.setInput(command)

	c.Update(tea.WindowSizeMsg{Width: 20, Height: 20})
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.modelMenu() || c.agent.Session().Alias != "second/same-id" || c.agent.Session().ID() != id || !c.agent.Session().HasTurns() || received != 0 {
		t.Fatal(c.View())
	}

	if c.editor.Value() != "unsent draft" || len(c.images) != 1 || c.images[0] != "image" {
		t.Fatal("draft with image was not restored")
	}

	c.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	c.showHistory()

	for _, entry := range c.thread {
		if strings.Contains(entry.text, "Model · ") {
			t.Fatal(entry.text)
		}
	}

	if _, err := c.agent.Turn(t.Context(), "second prompt"); err != nil {
		t.Fatal(err)
	}

	if received != 1 || !strings.Contains(c.status(), "139 tok") {
		t.Fatal(c.status())
	}
}

func TestStandardInputSetting(t *testing.T) {
	c := testChat(t)
	m := agent.Model{ID: "gpt-6.3-astra", ChatGPT: true, Provider: "openai", Responses: true}
	c.cfg.Models["main"] = m

	if n, _ := c.contextWindow(); n != 272000 || c.cfg.Context.AllowsExtended() {
		t.Fatal("expected standard context by default", n)
	}

	c.setInput("/settings extended off")
	c.settings("extended off")

	if n, _ := c.contextWindow(); n != 272000 || c.cfg.Context.AllowsExtended() {
		t.Fatal(n, c.View())
	}

	if p := c.cfg.ContextPolicy(agent.Model{ID: m.ID, Provider: "other", ContextWindow: 500000}); p.StandardLimit != 0 || p.Window != 500000 {
		t.Fatal(p)
	}

	c.setInput("/settings extended on")
	c.settings("extended on")

	if n, _ := c.contextWindow(); n != 872000 {
		t.Fatal(n)
	}
}

func TestModelPanelEffort(t *testing.T) {
	c := testChat(t)
	c.setInput("/model other")
	c.key(tea.KeyMsg{Type: tea.KeyRight})

	if !strings.Contains(c.View(), "[low]") || c.agent.Effort() != "" {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.agent.Session().Alias != "main" {
		t.Fatal(c.View())
	}

	c.setInput("/model other")
	c.key(tea.KeyMsg{Type: tea.KeyRight})
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.agent.Effort() != "low" || c.agent.Session().Alias != "other" {
		t.Fatal(c.View())
	}
}

func TestProviderGroups(t *testing.T) {
	c := testChat(t)
	c.setInput("/model ")

	if len(c.grouped) != 0 {
		t.Fatal("single provider")
	}

	for alias, m := range c.cfg.Models {
		m.Provider = "alpha"
		if alias == "other" {
			m.Provider = "beta"
		}

		c.cfg.Models[alias] = m
	}

	c.setInput("/model ")

	if !strings.Contains(c.View(), "alpha (2)") || !strings.Contains(c.View(), "beta (1)") || c.selectRow(5, 0) || !c.selectRow(5, 2) || c.menu[c.selected].value != "/model remote" {
		t.Fatal(c.View())
	}

	c.setInput("/model model")

	if !strings.Contains(c.View(), "alpha (1)") || !strings.Contains(c.View(), "beta (1)") {
		t.Fatal(c.View())
	}

	c.setInput("/model remote")

	if !strings.Contains(c.View(), "alpha (1)") || strings.Contains(c.View(), "beta (") {
		t.Fatal(c.View())
	}
}

func TestSessionGroups(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 10, 0, 0, time.Local)
	list := []agent.Summary{{ID: "today", Updated: now}, {ID: "yesterday", Updated: now.Add(-time.Hour)}, {ID: "week", Updated: now.AddDate(0, 0, -7)}, {ID: "old", Updated: now.AddDate(0, 0, -8)}, {ID: "pin", Pinned: true, Updated: now}}

	var c choiceList

	c.menu = sessionChoices(list, "", false, false)
	c.groupSessions(list, now, true, "")

	for i, want := range []string{"Pinned", "Today", "Yesterday", "2–7 days ago", "Older"} {
		if c.grouped[i*2].heading != want {
			t.Fatal(c.grouped)
		}
	}

	c.menu = sessionChoices(list, "", false, true)
	c.groupSessions(list, now, false, "")

	if c.grouped[0].heading != "Today" || len(c.grouped) != 9 {
		t.Fatal(c.grouped)
	}
}

func TestModelColumnAlignment(t *testing.T) {
	c := testChat(t)
	c.cfg.Models = map[string]agent.Model{
		"a": {ID: "first"}, "界界": {ID: "second"}, "longer-alias": {Provider: "other", ID: "third"},
	}
	c.setInput("/model ")

	view := c.View()
	if !strings.Contains(view, "a     first") || !strings.Contains(view, "界界  second") {
		t.Fatal(view)
	}
}

func TestSessionSearchDoesNotCombineTitleAndID(t *testing.T) {
	list := []agent.Summary{{ID: "chat-12345", Title: "history 2", Alias: "model1"}, {ID: "chat-99777", Title: "history 1"}}
	for _, mode := range []struct{ tree, reference bool }{{}, {tree: true}, {reference: true}} {
		got := sessionChoices(list, "History 1", mode.tree, mode.reference)
		if len(got) != 1 || got[0].value != "chat-99777" {
			t.Fatal(mode, got)
		}
	}

	list[0].Title = "history 10"
	if got := sessionChoices(list, "history 1", false, false); len(got) != 2 || got[0].value != "chat-99777" {
		t.Fatal(got)
	}
}

func TestModelListShowsKnownPrices(t *testing.T) {
	cached := 0.4
	c := testChat(t)
	c.cfg.Models = map[string]agent.Model{
		"api":  {ID: "vendor/paid", Provider: "work", Prices: &agent.Prices{Input: 1.25, Output: 5, Cached: &cached}},
		"sub":  {ID: "gpt-6.2-sol", Provider: "openai", ChatGPT: true},
		"free": {ID: "vendor/unpriced", Provider: "work"},
	}
	c.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	c.setInput("/model ")

	view := ansi.Strip(c.View())
	for _, want := range []string{"work/vendor/paid", "$1.25 in · $5 out per 1M", "openai/gpt-6.2-sol", "API equiv. $2 in · $10 out per 1M"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q: %s", want, view)
		}
	}

	if row := modelRow(view, "free"); strings.Contains(row, "per 1M") {
		t.Fatal("unknown price rendered a rate:", row)
	}

	// A price must not turn into a filter match for every paid model.
	c.setInput("/model 1M")

	if len(c.menu) != 0 {
		t.Fatal("filter matched prices:", c.menu)
	}

	c.setInput("/settings model ")

	if !strings.Contains(ansi.Strip(c.View()), "work/vendor/paid · $1.25 in · $5 out per 1M") {
		t.Fatal("default model list has no price:", ansi.Strip(c.View()))
	}
}

func modelRow(view, alias string) string {
	for _, row := range strings.Split(view, "\n") {
		if strings.Contains(row, " "+alias+"  ") {
			return row
		}
	}

	return ""
}
