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
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
)

func TestProviderWorkflow(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("TEST_TOKEN", "private-fixture-key")

	var gets, mode atomic.Int32

	requests := make(chan string, 10)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private-fixture-key" {
			t.Error("bad auth")
		}

		switch r.Method + " " + r.URL.Path {
		case "GET /gateway/v1/models":
			gets.Add(1)

			if r.ContentLength != 0 {
				t.Error("history leaked to discovery")
			}

			if code := int(mode.Load()); code != 0 {
				w.Header().Set("Location", "/unexpected")
				w.WriteHeader(code)

				return
			}

			_, _ = fmt.Fprint(w, `{"data":[{"id":"vendor/z"},{"id":"a"},{"id":"vendor/z"}]}`)
		case "POST /gateway/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			requests <- string(body)

			_, _ = fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"done"}}]}`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()

	path := filepath.Join(home, "test.yaml")
	config := fmt.Sprintf(`default: fast
providers:
  work:
    base_url: %s/gateway/v1/
    key_env: TEST_TOKEN
    discovery: true
    models:
      vendor/x: {context_window: 12345, efforts: []}
  other: {base_url: %s/gateway/v1, key_env: TEST_TOKEN}
  unused: {base_url: https://unused.invalid/v1, key_env: UNSET_API_KEY}
aliases:
  fast: work/vendor/x
`, server.URL, server.URL)
	write := func(text string) {
		t.Helper()

		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(config)

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = in.Close() }()

	var out, log bytes.Buffer

	run := func(args ...string) error {
		out.Reset()
		log.Reset()

		return Run(t.Context(), append([]string{"--config", path}, args...), "dev", in, &out, &log)
	}
	must := func(args ...string) {
		t.Helper()

		if err := run(args...); err != nil {
			t.Fatal(args, err)
		}
	}
	must("providers")

	if !strings.Contains(out.String(), "work\topenai-chat-completions\tbearer") || strings.Contains(out.String(), "private-fixture") {
		t.Fatal(out.String())
	}

	must("models")
	must("-p", "task")

	before := <-requests
	if !strings.Contains(before, `"model":"vendor/x"`) || gets.Load() != 0 {
		t.Fatal(before, gets.Load())
	}

	must("models", "work")
	must("models", "work")
	must("models")

	if gets.Load() != 1 || strings.Count(out.String(), "work/vendor/z") != 1 || strings.Contains(out.String(), "private-fixture") {
		t.Fatal(out.String(), gets.Load())
	}

	cfg, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	p := cfg.Providers["work"]

	file, err := p.cachePath("work")
	if err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info, err)
	}

	data, err := os.ReadFile(file)
	if err != nil || string(data) != "[\"a\",\"vendor/z\"]\n" {
		t.Fatal(string(data), err)
	}

	cfg.loadCatalogs()

	m := cfg.Models["fast"]
	if m.ContextWindow != 12345 || m.Efforts == nil {
		t.Fatal(m)
	}

	c := testChat(t)
	c.cfg = cfg
	c.agent = agent.New(m, nil, "")

	c.agent.Session().Alias = "fast"
	c.setInput("/model vendor/z")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.agent.Session().Alias != "work/vendor/z" {
		t.Fatal(c.View())
	}

	var entries strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&entries, "      extra-%d: {}\n", i)
	}

	write(strings.Replace(config, "    models:\n", "    models:\n"+entries.String(), 1))
	must("--model", "work/vendor/x", "-p", "task")
	write(config)

	if <-requests != before {
		t.Fatal("catalog changed request")
	}

	must("-p", "task")
	<-requests
	write(strings.Replace(config, "fast: work/vendor/x", "fast: work/vendor/y", 1))

	if run("-r", "-p", "resume") == nil || run("-r", "--model", "other/vendor/x", "-p", "resume") == nil || len(requests) > 0 {
		t.Fatal("unsafe resume")
	}

	must("-r", "--model", "work/vendor/new", "-p", "resume")

	if body := <-requests; !strings.Contains(body, "vendor/new") || !strings.Contains(body, "task") {
		t.Fatal(body)
	}

	stale := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(file, stale, stale); err != nil {
		t.Fatal(err)
	}

	mode.Store(503)
	must("models", "work")

	if gets.Load() != 2 || !strings.Contains(log.String(), "cached") || !strings.Contains(out.String(), "work/vendor/z") {
		t.Fatal(log.String(), out.String())
	}

	mode.Store(0)
	must("models", "work")
	must("models", "work", "--refresh")

	if gets.Load() != 4 {
		t.Fatal(gets.Load())
	}

	mode.Store(302)

	if run("models", "work", "--refresh") == nil {
		t.Fatal("accepted redirect")
	}

	t.Setenv("TEST_TOKEN", "other-account")
	must("models")

	if strings.Contains(out.String(), "vendor/z") {
		t.Fatal("cross-account cache")
	}

	t.Setenv("TEST_TOKEN", "private-fixture-key")
	mode.Store(403)

	if run("models", "work", "--refresh") == nil {
		t.Fatal("accepted auth failure")
	}

	must("models")

	if strings.Contains(out.String(), "vendor/z") {
		t.Fatal("stale unauthorized IDs")
	}
}

func TestLocalProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Authorization"]; ok {
			t.Error("unexpected auth")
		}

		if r.Method == "GET" {
			_, _ = fmt.Fprint(w, `{"data":[{"id":"coder:7b"}]}`)
			return
		}

		_, _ = fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer server.Close()

	cfg := configFile{Providers: map[string]provider{"local": {BaseURL: server.URL + "/v1", Auth: "none", Discovery: true}}}
	if err := cfg.prepare(); err != nil {
		t.Fatal(err)
	}

	if err := cfg.catalog(t.Context(), []string{"models", "local"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}

	a := agent.New(cfg.Models["local/coder:7b"], nil, "")
	if answer, err := a.Turn(t.Context(), "test"); err != nil || answer != "ok" {
		t.Fatal(answer, err)
	}
}

func TestProviderValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")

	const base = "providers:\n  p:\n    base_url: https://example.test/v1\n    key_env: API_KEY\n"
	for _, extra := range []string{"    auth: none", "    api: unknown", "    typo: true", "    models: {m: {url: https://another.test}}", "aliases: {a: missing/m}", "aliases: {a: b, b: p/m}", "aliases: {a: p/m}\nmodels: {a: {id: x}}", "models: {p/x: {id: x}}"} {
		if err := os.WriteFile(path, []byte(base+extra), 0o600); err != nil {
			t.Fatal(err)
		}

		if _, err := readConfig(path); err == nil {
			t.Errorf("accepted %s", extra)
		}
	}

	for _, url := range []string{"http://example.test", "https://user:pass@example.test", "https://example.test/?q=1", "https://example.test/#secret"} {
		p := provider{BaseURL: url, KeyEnv: "KEY"}
		if p.validate() == nil {
			t.Errorf("accepted %s", url)
		}
	}
}

func TestLoginPicker(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(home)

	c := testChat(t)
	if err := c.cfg.prepare(); err != nil {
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

	if _, err := c.agent.Turn(t.Context(), "task"); err == nil || !strings.Contains(err.Error(), "/login openai") {
		t.Fatal(err)
	}

	for _, p := range []provider{{Auth: "chatgpt", BaseURL: "https://example.test"}, {Auth: "chatgpt", Discovery: true}, {Auth: "chatgpt", KeyEnv: "TEST"}, {Auth: "chatgpt", API: chatAPI}} {
		if p.validate() == nil {
			t.Fatal("accepted unsafe OAuth profile")
		}
	}
}

func TestBuiltinCatalogs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	c := testChat(t)
	if err := c.cfg.prepare(); err != nil {
		t.Fatal(err)
	}

	for _, p := range c.cfg.Providers {
		if p.KeyEnv != "" {
			t.Setenv(p.KeyEnv, "")
		}
	}

	c.cfg.loadCatalogs()

	if len(c.cfg.Models) != 3 {
		t.Fatal("disconnected presets pollute picker")
	}

	p := c.cfg.Providers["groq"].profile("groq")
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

	var out bytes.Buffer
	if err := c.cfg.catalog(t.Context(), []string{"models", "openai"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "openai/gpt-6.3-astra") || strings.Contains(out.String(), "openai-api/") {
		t.Fatal(out.String())
	}

	c.setInput("/model openai/")

	if c.menu[c.selected].value != "/model openai/gpt-6.3-astra" {
		t.Fatal(c.View())
	}

	m := c.cfg.Models["openai/gpt-6.3-astra"]
	if limit, _ := referenceWindow(m); !m.ChatGPT || !m.Responses || limit != 872000 {
		t.Fatal(m)
	}

	api, _, err := c.cfg.selectModel("openai-api/gpt-6.3-astra")
	if err != nil || api.ChatGPT || api.KeyEnv != "OPENAI_API_KEY" {
		t.Fatal("API key and subscription mixed")
	}
}

func TestPresetOverrides(t *testing.T) {
	cfg := configFile{Providers: map[string]provider{"groq": {BaseURL: "https://example.test", KeyEnv: "MY_GROQ_KEY"}}, Models: map[string]agent.Model{"openai/legacy": {ID: "legacy"}}}
	if err := cfg.prepare(); err != nil {
		t.Fatal(err)
	}

	if _, ok := cfg.Providers["openai"]; ok {
		t.Fatal("builtin shadowed legacy namespace")
	}

	m, _, err := cfg.selectModel("groq/custom")
	if err != nil || m.URL != "https://example.test/chat/completions" || m.KeyEnv != "MY_GROQ_KEY" || cfg.Providers["groq"].Discovery {
		t.Fatal(m, err)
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
	c.cfg.Providers = map[string]provider{"second": {BaseURL: server.URL, Auth: "none"}}

	c.setInput("/model first")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.agent.Session().Alias != "first" {
		t.Fatal(c.status())
	}

	if _, err := c.agent.Turn(t.Context(), "first prompt"); err != nil {
		t.Fatal(err)
	}

	id := c.agent.Session().ID()

	const (
		command = "/model second/same-id"
		action  = "Switch & share chat → second/same-id ("
	)

	c.setInput(command)
	c.key(tea.KeyMsg{Type: tea.KeyEnter}) // Resolve the unlisted model without sharing.

	if !strings.Contains(c.View(), action) || c.agent.Session().Alias != "first" || received != 0 {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.modelMenu() || c.agent.Session().Alias != "first" {
		t.Fatal("cancelled choice switched")
	}

	c.setDraft(agent.Input{Text: "unsent draft", Images: []string{"image"}})
	c.key(tea.KeyMsg{Type: tea.KeyCtrlP})
	c.setInput(command)

	c.Update(tea.WindowSizeMsg{Width: 20, Height: 20})
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if !c.modelMenu() || c.agent.Session().Alias != "first" || received != 0 {
		t.Fatal("switched while the share action was clipped")
	}

	c.Update(tea.WindowSizeMsg{Width: 80, Height: 20})

	if !strings.Contains(c.View(), action) {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.modelMenu() || c.agent.Session().Alias != "second/same-id" || c.agent.Session().ID() != id || !c.agent.Session().HasTurns() || received != 0 {
		t.Fatal(c.View())
	}

	if c.editor.Value() != "unsent draft" || len(c.images) != 1 || c.images[0] != "image" {
		t.Fatal("draft with image was not restored")
	}

	if _, err := c.agent.Turn(t.Context(), "second prompt"); err != nil {
		t.Fatal(err)
	}

	if received != 1 || !strings.Contains(c.status(), "139 tok") {
		t.Fatal(c.status())
	}
}

func TestCatalogContextLimits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	var requests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)

		if r.URL.Path != "/models" {
			t.Error(r.URL.Path)
		}

		_, _ = io.WriteString(w, `{"data":[{"id":"a","context_length":512000,"ignored":"do-not-save"},{"id":"b","context_window":128000},{"id":"c","context_window":"oops"},{"id":"d","context_window":9999}]}`)
	}))
	defer server.Close()

	cfg := configFile{Providers: map[string]provider{"fixture": {BaseURL: server.URL, Discovery: true, Auth: "none", Models: map[string]agent.Model{"d": {ContextWindow: 2048}}}}, Aliases: map[string]string{"main": "fixture/a"}}
	if err := cfg.prepare(); err != nil {
		t.Fatal(err)
	}

	p := cfg.Providers["fixture"]
	if _, err := p.listModels(t.Context(), "fixture", true, io.Discard); err != nil {
		t.Fatal(err)
	}

	path, err := p.cachePath("fixture")
	if err != nil {
		t.Fatal(err)
	}

	if data, err := os.ReadFile(path); err != nil || bytes.Contains(data, []byte("do-not-save")) {
		t.Fatal("wrong cached metadata", err)
	}

	cfg.loadCatalogs()

	for name, want := range map[string]int{"main": 512000, "fixture/a": 512000, "fixture/b": 128000, "fixture/c": 0, "fixture/d": 2048} {
		if got := cfg.Models[name].ContextWindow; got != want {
			t.Errorf("%s: %d != %d", name, got, want)
		}
	}

	stale := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}

	cfg.loadCatalogs()

	if cfg.Models["main"].ContextWindow != 0 || requests.Load() != 1 {
		t.Fatal("stale window or extra API request")
	}
}

func TestCatalogRates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Error("unexpected request")
		}

		_, _ = io.WriteString(w, `{"data":[{"id":"priced","pricing":{"currency":"USD","unit":"per_million_tokens","prompt":"0.15","completion":0.6,"input_cache_read":"0.003"}},{"id":"ids-only"},{"id":"unitless","pricing":{"prompt":1,"completion":2}}]}`)
	}))
	defer srv.Close()

	cfg := configFile{Providers: map[string]provider{"gateway-fixture": {BaseURL: srv.URL, Auth: "none", Discovery: true}}, Aliases: map[string]string{"cheap": "gateway-fixture/priced"}}
	if err := cfg.prepare(); err != nil {
		t.Fatal(err)
	}

	p := cfg.Providers["gateway-fixture"]
	if _, err := p.listModels(t.Context(), "gateway-fixture", true, io.Discard); err != nil {
		t.Fatal(err)
	}

	selected, _, err := cfg.selectModel("cheap")
	if err != nil || selected.Prices == nil || selected.Prices.Input != .15 || *selected.Prices.Cached != .003 || selected.Prices.Reference {
		t.Fatal(selected.Prices, err)
	}

	cfg.loadCatalogs()

	if cfg.Models["gateway-fixture/ids-only"].Prices != nil || cfg.Models["gateway-fixture/unitless"].Prices != nil {
		t.Fatal("guessed tariff")
	}

	manual := cfg.Models["cheap"]
	manual.Prices = &agent.Prices{Input: 10, Output: 20}

	cfg.Models["cheap"] = manual
	if got, _, err := cfg.selectModel("cheap"); err != nil || got.Prices.Input != 10 {
		t.Fatal("overwrote explicit rates", err)
	}

	pth, err := p.cachePath("gateway-fixture")
	if err != nil {
		t.Fatal(err)
	}

	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(pth, old, old); err != nil {
		t.Fatal(err)
	}

	cfg.loadCatalogs()

	if cfg.Models["cheap"].Prices != nil {
		t.Fatal("used stale catalog tariff")
	}
}

func TestReferenceAndOpenRouterRates(t *testing.T) {
	const metadata = `{"prompt":"0.000002","completion":"0.00001","input_cache_read":"0.0000001"}`
	if p := catalogPrices([]byte(metadata), true); p == nil || p.Input != 2 || p.Output != 10 || math.Abs(*p.Cached-.1) > 1e-12 {
		t.Fatal(p)
	}

	if p := catalogPrices([]byte(metadata), false); p != nil {
		t.Fatal("inferred rates without units")
	}

	if p := referencePrices(agent.Model{ID: "gpt-6.2-sol", ChatGPT: true}); p == nil || !p.Reference || p.Above != 272000 {
		t.Fatal(p)
	}

	for _, m := range []agent.Model{{ID: "gpt-6.2-sol", Provider: "team"}, {ID: "gpt-6.2-sol", Provider: "openai-api", URL: "https://fixture.invalid/responses"}, {ID: "unlisted", ChatGPT: true}} {
		if referencePrices(m) != nil {
			t.Fatal("wrong gateway rate")
		}
	}
}

func TestNativeAnthropicCatalog(t *testing.T) {
	t.Setenv("NATIVE_FIXTURE_KEY", "test-key")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("x-api-key") != "test-key" || r.Header.Get("anthropic-version") != agent.AnthropicVersion || r.Header.Get("Authorization") != "" {
			t.Error("invalid catalog headers")
		}

		_, _ = io.WriteString(w, `{"data":[{"id":"fixture-model"}]}`)
	}))
	defer srv.Close()

	cfg := configFile{Providers: map[string]provider{"native-fixture": {API: anthropicAPI, BaseURL: srv.URL + "/v1", KeyEnv: "NATIVE_FIXTURE_KEY", Discovery: true, Models: map[string]agent.Model{"fixture-model": {MaxOutputTokens: 8192}}}}}
	if err := cfg.prepare(); err != nil {
		t.Fatal(err)
	}

	p := cfg.Providers["native-fixture"]

	catalog, err := p.listModels(t.Context(), "native-fixture", true, io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	cfg.addCatalog("native-fixture", catalog)

	model, _, err := cfg.selectModel("native-fixture/fixture-model")
	if err != nil || p.Auth != "x-api-key" || !model.Anthropic || model.AnthropicBearer || model.Responses || model.MaxOutputTokens != 8192 || model.URL != srv.URL+"/v1/messages" {
		t.Fatal(model, err)
	}

	p.Auth = "bearer"
	if m := p.model("native-fixture", "fixture-model"); !m.AnthropicBearer {
		t.Fatal("gateway bearer mode lost")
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

	if p := c.cfg.contextPolicy(agent.Model{ID: m.ID, Provider: "other", ContextWindow: 500000}); p.StandardLimit != 0 || p.Window != 500000 {
		t.Fatal(p)
	}

	c.setInput("/settings extended on")
	c.settings("extended on")

	if n, _ := c.contextWindow(); n != 872000 {
		t.Fatal(n)
	}
}
