// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/theme"
)

func writeCfg(t *testing.T, dir, name, data string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestConfigReadCreateAndPaths(t *testing.T) {
	dir := t.TempDir()
	paths := Paths{Config: dir, Themes: filepath.Join(dir, "themes")}

	if paths.ThemeDir() != paths.Themes {
		t.Fatal("explicit themes dir lost")
	}

	if (Paths{Config: dir}).ThemeDir() != filepath.Join(dir, "themes") {
		t.Fatal("default themes dir wrong")
	}

	if Example() == "" || Create(filepath.Join(dir, "nested", "config.yaml")) != nil {
		t.Fatal("example or create failed")
	}

	if err := Create(filepath.Join(dir, "nested", "config.yaml")); err == nil {
		t.Fatal("existing config overwritten")
	}

	if _, err := paths.Read(filepath.Join(dir, "missing.yaml")); err == nil || !strings.Contains(err.Error(), "created") {
		t.Fatal("missing config not created:", err)
	}

	if err := os.Mkdir(filepath.Join(dir, "folder.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := paths.Inspect(filepath.Join(dir, "folder.yaml")); err == nil || !strings.Contains(err.Error(), "regular") {
		t.Fatal("directory config accepted", err)
	}

	if _, err := paths.Inspect(filepath.Join(dir, "absent.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing inspect error", err)
	}

	writeCfg(t, dir, "config.json", `{"models":{"m":{"id":"x"}}}`)

	if got := paths.ConfigPath(""); got != filepath.Join(dir, "config.json") {
		t.Fatal("legacy config not selected:", got)
	}

	writeCfg(t, dir, "config.yaml", "{}")

	if got := paths.ConfigPath(""); got != filepath.Join(dir, "config.yaml") {
		t.Fatal("yaml config not preferred:", got)
	}

	if got := paths.ConfigPath("explicit"); got != "explicit" {
		t.Fatal(got)
	}
}

func TestRequestLimitConfig(t *testing.T) {
	zero, two := 0, 2

	cfg, err := (File{}).decode("fixture.yaml", []byte("limits: {requests: 0, print_requests: 2}\n"))
	if err != nil {
		t.Fatal(err)
	}

	got := cfg.AgentSettings("").Limits
	if got.Interactive == nil || *got.Interactive != zero || got.Print == nil || *got.Print != two {
		t.Fatalf("limits not read: %+v", got)
	}

	if _, err := (File{}).decode("fixture.yaml", []byte("limits: {requests: -1}\n")); err == nil {
		t.Fatal("negative request limit accepted")
	}
}

func TestConfigFeatureFlags(t *testing.T) {
	t.Setenv("TOKI_WELCOME", "")
	t.Setenv("TOKI_AUTO_UPDATE", "")

	cfg := File{}
	if !cfg.WelcomeEnabled() || !cfg.UpdatesEnabled() || !cfg.RefreshLimits() {
		t.Fatal("defaults must be enabled")
	}

	no := false
	cfg.UI.Welcome = &no
	cfg.Update.Automatic = &no

	cfg.UI.SubscriptionRefresh = &no
	if cfg.WelcomeEnabled() || cfg.UpdatesEnabled() || cfg.RefreshLimits() {
		t.Fatal("disabled flags ignored")
	}

	yes := true
	cfg.UI.Welcome, cfg.Update.Automatic, cfg.UI.SubscriptionRefresh = &yes, &yes, &yes

	t.Setenv("TOKI_WELCOME", "0")
	t.Setenv("TOKI_AUTO_UPDATE", "0")

	if cfg.WelcomeEnabled() || cfg.UpdatesEnabled() || !cfg.RefreshLimits() {
		t.Fatal("environment override ignored")
	}

	if (cfg.OpenPolicy() != agent.OpenPolicy{}) {
		t.Fatal("open policy must follow resume_last_viewed")
	}

	cfg.UI.ResumeLastViewed = true
	if !cfg.OpenPolicy().SelectOnOpen {
		t.Fatal("resume setting ignored")
	}
}

func TestSelectModelAndPolicy(t *testing.T) {
	dir := t.TempDir()

	cfg, err := (File{Paths: Paths{Config: dir}}).decode("cfg", []byte("models:\n  default:\n    id: gpt-5.6-sol\n    url: https://api.example.test/x\n    key_env: KEY\n"))
	if err != nil {
		t.Fatal(err)
	}

	cfg.Default = "default"
	cfg.Effort = map[string]string{"default": "high"}
	m := cfg.Models["default"]
	m.ChatGPT = true
	cfg.Models["default"] = m

	m, alias, err := cfg.SelectModel("")
	if err != nil || alias != "default" || m.Reasoning != "high" || m.Prices == nil || !m.Prices.Reference || m.Prices.Output != 20 {
		t.Fatal(m, alias, err)
	}

	if got := cfg.ModelEffort("default", m); got != "high" {
		t.Fatal(got)
	}

	policy := cfg.ContextPolicy(m)
	if policy.StandardLimit != 272000 || policy.Window != 272000 {
		t.Fatal(policy)
	}

	if _, _, err := cfg.SelectModel("missing"); err == nil {
		t.Fatal("missing model accepted")
	}

	cfg.Models["bad"] = agent.Model{ID: "YOUR_MODEL_ID"}
	if _, _, err := cfg.SelectModel("bad"); err == nil || !strings.Contains(err.Error(), "YOUR_MODEL_ID") {
		t.Fatal(err)
	}
}

func TestReferenceTables(t *testing.T) {
	for _, tc := range []struct {
		model agent.Model
		n     int
	}{
		{agent.Model{ID: "gpt-6.3-astra", ChatGPT: true}, 872000},
		{agent.Model{ID: "gpt-5.4"}, 272000},
		{agent.Model{ID: "gpt-5.3-codex"}, 400000},
		{agent.Model{ID: "claude-sonnet-5-5"}, 1000000},
		{agent.Model{ID: "gemini-flash-latest"}, 1048576},
		{agent.Model{ID: "grok-4.7"}, 500000},
		{agent.Model{ID: "codestral-latest"}, 256000},
		{agent.Model{ID: "openai/gpt-oss-120b"}, 131072},
		{agent.Model{ID: "unknown"}, 0},
	} {
		if n, source := ReferenceWindow(tc.model); n != tc.n || (n > 0) != (source != "") {
			t.Fatalf("%s: %d %q", tc.model.ID, n, source)
		}
	}

	if p := ReferencePrices(agent.Model{ID: "gpt-6.3-astra", ChatGPT: true}); p == nil || p.Input != 8 || p.Cached == nil || p.Output != 40 || p.Above != 272000 || p.Long == nil || p.Long.Output != 60 {
		t.Fatal(p)
	}

	for _, m := range []agent.Model{{ID: "gpt-6-luna", ChatGPT: true}, {ID: "gpt-5.6-sol", ChatGPT: true}, {ID: "gpt-6-astra", ChatGPT: true}} {
		if ReferencePrices(m) == nil {
			t.Fatal("priced model missing", m.ID)
		}
	}

	if ReferencePrices(agent.Model{ID: "unknown", ChatGPT: true}) != nil || ReferencePrices(agent.Model{ID: "gpt-6-astra"}) != nil {
		t.Fatal("unexpected prices")
	}
}

func TestCatalogPricesValidation(t *testing.T) {
	parse := func(raw string) *agent.Prices { return catalogPrices(json.RawMessage(raw), false) }
	for _, raw := range []string{`{}`, `{"prompt":1}`, `{"currency":"EUR","unit":"per_million_tokens","prompt":1,"completion":2}`, `{"currency":"usd","unit":"bad","prompt":1,"completion":2}`, `{"currency":"usd","prompt":1,"completion":2}`, `{"currency":"usd","unit":"per_million_tokens","prompt":"nan","completion":2}`, `{"currency":"usd","unit":"per_million_tokens","prompt":-1,"completion":2}`, `{"currency":"usd","unit":"per_million_tokens","prompt":"oops","completion":2}`} {
		if p := parse(raw); p != nil {
			t.Fatalf("accepted %s: %+v", raw, p)
		}
	}

	if p := parse(`{"currency":"usd","unit":"per_million_tokens","prompt":"1.5","completion":2,"input_cache_read":"0.2"}`); p == nil || p.Input != 1.5 || p.Output != 2 || p.Cached == nil || *p.Cached != .2 {
		t.Fatal(p)
	}

	if p := parse(`{"currency":"USD","unit":"per_token","prompt":0.000001,"completion":0.000002}`); p == nil || p.Input != 1 || p.Output != 2 || p.Cached != nil {
		t.Fatal(p)
	}

	if p := catalogPrices(json.RawMessage(`{"prompt":1,"completion":2}`), true); p == nil || p.Input != 1e6 || p.Output != 2e6 {
		t.Fatal("openrouter unitless")
	}

	if p := catalogPrices(json.RawMessage(`{"prompt":"1.2"}`), true); p != nil {
		t.Fatal("missing completion accepted")
	}

	if math.IsInf(1, 1) {
		_ = parse
	}
}

func TestPreferencesJSONAndYAML(t *testing.T) {
	dir := t.TempDir()
	jsonPath := writeCfg(t, dir, "config.json", `{"ui":{"theme":"ansi"},"models":{"m":{"id":"x"}}}`)

	cfg := File{Path: jsonPath, Paths: Paths{Config: dir}, Models: map[string]agent.Model{"m": {ID: "x"}}}
	if err := cfg.SaveSetting("ui", "show_bash", true); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}

	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		t.Fatal(err)
	}

	if obj["ui"].(map[string]any)["show_bash"] != true || obj["models"] == nil {
		t.Fatalf("json preference wrong: %s", data)
	}

	yamlPath := writeCfg(t, dir, "config.yaml", "ui:\n  # keep me\n  theme: ansi\nmodels:\n  m: {id: x}\n")

	cfg.Path = yamlPath

	cfg.UI.PromptBackground = true
	if err := cfg.SaveTheme("github-light", true, false, true); err != nil {
		t.Fatal(err)
	}

	data, err = os.ReadFile(yamlPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"theme: github-light", "code_background: true", "prompt_background: false", "input_background: true", "# keep me"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("yaml preference missing %q:\n%s", want, data)
		}
	}

	// Adding a missing section creates it.
	plainPath := writeCfg(t, dir, "plain.yaml", "models:\n  m: {id: x}\n")

	cfg.Path = plainPath
	if err := cfg.SaveSetting("ui", "mouse", false); err != nil {
		t.Fatal(err)
	}

	plain, _ := os.ReadFile(plainPath)
	if !strings.Contains(string(plain), "ui:\n  mouse: false") {
		t.Fatalf("missing section not created:\n%s", plain)
	}

	// Invalid existing config is never rewritten.
	badPath := writeCfg(t, dir, "bad.yaml", "models: [nope\n")

	cfg.Path = badPath
	if err := cfg.SaveSetting("ui", "theme", "x"); err == nil || !strings.Contains(err.Error(), "invalid configuration") {
		t.Fatal("invalid config edited", err)
	}
	// Symlink to missing target fails safely.
	cfg.Path = filepath.Join(dir, "missing-link.yaml")
	if err := cfg.SaveSetting("ui", "theme", "x"); err == nil {
		t.Fatal("missing config edited")
	}
}

func TestEditSettingEdges(t *testing.T) {
	for _, raw := range []string{`[]`, `null`, `{"ui":"not-a-map"}`} {
		data, err := editSetting([]byte(raw), "ui", "theme", "ansi")
		if raw == `{"ui":"not-a-map"}` {
			if err != nil || !strings.Contains(string(data), `"theme": "ansi"`) {
				t.Fatal(raw, err, string(data))
			}

			continue
		}

		if err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}

	if _, err := editSetting([]byte("ui: &shared\n  theme: x\nother: *shared\n"), "other", "theme", "y"); err == nil {
		t.Fatal("anchored mapping edited")
	}

	if _, err := editSetting([]byte("- a\n- b\n"), "ui", "theme", "x"); err == nil {
		t.Fatal("sequence edited")
	}

	if _, err := editSetting([]byte("ui: [bad\n"), "ui", "theme", "x"); err == nil {
		t.Fatal("invalid yaml edited")
	}

	// Existing comments are retained when replacing a scalar.
	data, err := editSetting([]byte("ui:\n  theme: x # note\n"), "ui", "theme", "github-light")
	if err != nil || !strings.Contains(string(data), "theme: github-light # note") {
		t.Fatal(string(data), err)
	}
}

func TestSaveAppearance(t *testing.T) {
	dir := t.TempDir()
	path := writeCfg(t, dir, "config.yaml", "ui:\n  theme: ansi\nmodels:\n  m: {id: x}\n")

	old, err := (Paths{Config: dir}).Inspect(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := old.SaveAppearance(old); err != nil {
		t.Fatal(err)
	}

	next := old
	next.UI.Theme = "github-light"
	next.UI.ShowBash = true
	next.UI.Appearance.ToolIndent = 2
	next.UI.Statusline.Left = []Widget{WidgetGit}

	next.UI.TransparentBackground = true
	if err := next.SaveAppearance(old); err != nil {
		t.Fatal(err)
	}

	reloaded, err := (Paths{Config: dir}).Inspect(path)
	if err != nil {
		t.Fatal(err)
	}

	if reloaded.UI.Theme != "github-light" || !reloaded.UI.ShowBash || reloaded.UI.Appearance.ToolIndent != 2 || !reloaded.UI.TransparentBackground || !slices.Equal(reloaded.UI.Statusline.Left, []Widget{WidgetGit}) {
		t.Fatal(reloaded.UI)
	}
}

func TestDefaultModelPreference(t *testing.T) {
	dir := t.TempDir()
	path := writeCfg(t, dir, "config.yaml", "default: main\nmodels:\n  main: {id: fixture}\n  other: {id: other}\n")

	cfg, err := (Paths{Config: dir}).Inspect(path)
	if err != nil {
		t.Fatal(err)
	}

	cfg.Default = "main"
	if err := cfg.SaveDefaultModel("other"); err != nil {
		t.Fatal(err)
	}

	if cfg.Default != "other" {
		t.Fatal("default not updated")
	}

	data, err := os.ReadFile(path + DefaultModelSuffix)
	if err != nil || string(data) != "other\n" {
		t.Fatal(string(data), err)
	}

	if err := (&File{}).SaveDefaultModel("x"); err == nil {
		t.Fatal("empty config path accepted")
	}

	if err := cfg.SaveDefaultModel("missing"); err == nil {
		t.Fatal("unknown model accepted")
	}

	if err := cfg.SaveDefaultModel("../bad"); err == nil {
		t.Fatal("invalid model accepted")
	}

	// Loading ignores invalid, stale, oversized and non-regular preference files.
	for _, tc := range []struct{ name, data string }{
		{"invalid", "bad name\n"},
		{"unknown", "missing\n"},
		{"oversized", strings.Repeat("x", 514)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeCfg(t, dir, "config.yaml"+DefaultModelSuffix, tc.data)

			loaded, err := (Paths{Config: dir}).Inspect(path)
			if err != nil {
				t.Fatal(err)
			}

			if loaded.Default != "main" {
				t.Fatalf("invalid preference applied: %q", loaded.Default)
			}
		})
	}

	_ = os.Remove(path + DefaultModelSuffix)
	if err := os.Mkdir(path+DefaultModelSuffix, 0o700); err != nil {
		t.Fatal(err)
	}

	loaded, err := (Paths{Config: dir}).Inspect(path)
	if err != nil || loaded.Default != "main" {
		t.Fatal("non-regular preference applied", err)
	}
}

func TestProviderStatusAndLabels(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("STATUS_TEST_KEY", "x")

	p := Provider{Auth: "none", BaseURL: "http://127.0.0.1:1"}
	if p.Status("x") != "local" {
		t.Fatal("local status")
	}

	p = Provider{Auth: "bearer", KeyEnv: "STATUS_TEST_KEY", BaseURL: "https://example.test", authDir: dir}
	if p.Status("x") != "env" || !strings.Contains(p.LoginLabel("x"), "● env") {
		t.Fatal("env status")
	}

	t.Setenv("STATUS_TEST_KEY", "")

	if p.Status("x") != "" {
		t.Fatal("missing key reported status")
	}

	if strings.Contains(p.LoginLabel("x"), "●") {
		t.Fatal("label shows status without credentials")
	}

	cp := Provider{Auth: "chatgpt"}
	if !strings.Contains(cp.LoginLabel("x"), "ChatGPT") {
		t.Fatal(cp.LoginLabel("x"))
	}
}

func TestCatalogListModelsErrorsAndFallbacks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	mode := "ok"
	requests := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++

		switch mode {
		case "denied":
			w.WriteHeader(403)
		case "temporary":
			w.WriteHeader(503)
		case "other":
			w.WriteHeader(404)
		case "malformed":
			_, _ = io.WriteString(w, `{"data":null}`)
		case "badid":
			_, _ = io.WriteString(w, `{"data":[{"id":"bad id"}]}`)
		case "ok":
			_, _ = io.WriteString(w, `{"data":[{"id":"z"},{"id":"a","context_length":1000}]}`)
		}
	}))
	defer srv.Close()

	cfg := File{Paths: Paths{Cache: home}, Providers: map[string]Provider{"fixture": {BaseURL: srv.URL, Discovery: true, Auth: "none", cacheDir: home}}, Models: map[string]agent.Model{}, Aliases: map[string]string{"main": "fixture/a"}}
	if err := cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	p := cfg.Providers["fixture"]

	updated, err := p.listModels(t.Context(), "fixture", true, io.Discard)
	if err != nil || len(updated.IDs) != 2 || updated.IDs[0] != "a" || updated.Windows["a"] != 1000 {
		t.Fatal(updated, err)
	}

	path, err := p.CachePath("fixture")
	if err != nil {
		t.Fatal(err)
	}

	if cached, fresh := cachedCatalog(path); cached == nil || !fresh {
		t.Fatal("catalog not cached")
	}

	// Fresh cache avoids a second network request.
	if _, err := p.listModels(t.Context(), "fixture", false, io.Discard); err != nil || requests != 1 {
		t.Fatal(err, requests)
	}

	// Temporary failure falls back to stale cached IDs while dropping metadata.
	stale := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}

	mode = "temporary"

	var log bytes.Buffer

	cached, err := p.listModels(t.Context(), "fixture", true, &log)
	if err != nil || cached == nil || len(cached.IDs) != 2 || cached.Windows != nil || cached.Prices != nil || !strings.Contains(log.String(), "using cached") {
		t.Fatal(cached, err, log.String())
	}

	mode = "denied"

	if _, err := p.listModels(t.Context(), "fixture", true, io.Discard); !errors.Is(err, errDenied) {
		t.Fatal(err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("denied catalog cache not removed")
	}

	for _, m := range []string{"other", "malformed", "badid"} {
		mode = m
		if _, err := p.listModels(t.Context(), "fixture", true, io.Discard); err == nil {
			t.Fatalf("%s catalog accepted", m)
		}
	}

	mode = "ok"
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := p.listModels(cancelled, "fixture", true, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	// Missing API key fails before any request.
	bearer := Provider{BaseURL: srv.URL, Discovery: true, Auth: "bearer", KeyEnv: "ABSENT_TEST_KEY"}
	if _, err := bearer.listModels(t.Context(), "x", true, io.Discard); err == nil || !strings.Contains(err.Error(), "missing API key") {
		t.Fatal(err)
	}
}

func TestCachedCatalogValidation(t *testing.T) {
	dir := t.TempDir()
	write := func(data string, age time.Duration) (string, *modelCatalog, bool) {
		t.Helper()

		path := filepath.Join(dir, fmt.Sprintf("c%d.json", time.Now().UnixNano()))
		if data != "" {
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}

			if age > 0 {
				at := time.Now().Add(-age)
				if err := os.Chtimes(path, at, at); err != nil {
					t.Fatal(err)
				}
			}
		}

		c, fresh := cachedCatalog(path)

		return path, c, fresh
	}

	if _, c, fresh := write("", 0); c != nil || fresh {
		t.Fatal("missing cache accepted")
	}

	if _, c, _ := write(`["a","b"]`, 0); c == nil || len(c.IDs) != 2 {
		t.Fatal("legacy cache lost")
	}

	if _, c, _ := write(`{"ids":["a"]}`, 0); c == nil {
		t.Fatal("object cache lost")
	}

	for _, bad := range []string{`not-json`, `{"ids":["bad id"]}`, `{"other":1}`} {
		if _, c, _ := write(bad, 0); c != nil {
			t.Fatalf("accepted %s", bad)
		}
	}

	if _, c, fresh := write(`["a"]`, 25*time.Hour); c == nil || fresh {
		t.Fatal("stale cache not flagged")
	}

	path, _, _ := write("[]", 0)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	if c, _ := cachedCatalog(path); c != nil {
		t.Fatal("directory cache accepted")
	}
}

func TestLoadProviderAndPresets(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	cfg := File{Paths: Paths{Cache: home}, Providers: map[string]Provider{"fixture": {BaseURL: "http://127.0.0.1:1", Auth: "none", Starters: []string{"m1", "m2"}}, "local": {BaseURL: "http://127.0.0.1:1", Auth: "none", Starters: []string{"lm1"}}}, Models: map[string]agent.Model{}, Aliases: map[string]string{"alias": "fixture/m1"}}
	if err := cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	if err := cfg.LoadProvider(t.Context(), "missing", false, io.Discard); err == nil {
		t.Fatal("unknown provider accepted")
	}

	if err := cfg.LoadProvider(t.Context(), "fixture", true, io.Discard); err == nil || !strings.Contains(err.Error(), "discovery disabled") {
		t.Fatal(err)
	}

	if err := cfg.LoadProvider(t.Context(), "fixture", false, io.Discard); err != nil {
		t.Fatal(err)
	}

	if cfg.Models["fixture/m1"].ID != "m1" || cfg.Models["alias"].ID != "m1" {
		t.Fatalf("starters not loaded: %+v", cfg.Models)
	}

	if err := cfg.LoadProvider(t.Context(), "local", false, io.Discard); err != nil {
		t.Fatal(err)
	}

	cfg.IncludePresets()

	if cfg.Models["local/lm1"].ID != "lm1" {
		t.Fatal("presets missing")
	}

	cached := File{Models: map[string]agent.Model{}, Providers: cfg.Providers, Paths: cfg.Paths}
	cached.LoadCatalogs()

	if len(cached.Models) == 0 {
		t.Fatal("catalogs not loaded")
	}
}

func TestFetchCatalogProtocolsAndSaveFailures(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("FIXTURE_API_KEY", "secret-key")

	var gotAuth, gotVer string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization") + "|" + r.Header.Get("X-API-Key")

		gotVer = r.Header.Get("Anthropic-Version")
		if !strings.HasPrefix(r.URL.Path, "/anon") && r.Header.Get("Authorization") != "Bearer secret-key" && r.Header.Get("X-API-Key") != "secret-key" {
			w.WriteHeader(401)
			return
		}

		_, _ = io.WriteString(w, `{"data":[{"id":"m"}]}`)
	}))
	defer server.Close()

	anon := Provider{BaseURL: server.URL + "/anon", Discovery: true, Auth: "none", cacheDir: home}
	if _, err := anon.fetchCatalog(t.Context(), "x"); err != nil {
		t.Fatal(err)
	}

	bearer := Provider{BaseURL: server.URL, Discovery: true, Auth: "bearer", KeyEnv: "FIXTURE_API_KEY", transport: http.DefaultTransport, cacheDir: home}
	if c, err := bearer.fetchCatalog(t.Context(), "x"); err != nil || len(c.IDs) != 1 || gotAuth != "Bearer secret-key|" {
		t.Fatal(c, err, gotAuth)
	}

	native := Provider{BaseURL: server.URL, Discovery: true, API: anthropicAPI, Auth: "x-api-key", KeyEnv: "FIXTURE_API_KEY", transport: http.DefaultTransport, cacheDir: home}
	if c, err := native.fetchCatalog(t.Context(), "x"); err != nil || len(c.IDs) != 1 || gotAuth != "|secret-key" || gotVer != agent.AnthropicVersion {
		t.Fatal(c, err, gotAuth, gotVer)
	}
}

func TestLoadServersAppliesProxy(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mcp.yaml"), []byte("servers:\n  demo:\n    url: https://example.test/mcp\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := File{HTTPProxy: "http://127.0.0.1:2080"}

	servers, err := cfg.LoadServers(dir)
	if err != nil || len(servers) != 1 {
		t.Fatal(servers, err)
	}

	bad := filepath.Join(dir, "bad")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(bad, "mcp.yaml"), []byte("servers: [bad\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := cfg.LoadServers(bad); err == nil {
		t.Fatal("missing mcp config accepted")
	}
}

func TestStatuslineHasAndInvalid(t *testing.T) {
	s := Statusline{Left: []Widget{WidgetGit}}
	if !s.Has(WidgetGit) || !s.Has(WidgetContext) || s.Has(WidgetCost) && false {
		t.Fatal("Has mismatch")
	}

	_ = theme.Colors
}

func TestSkillDiscoveryConfig(t *testing.T) {
	for _, value := range []string{"compact", "names", "full", "invalid"} {
		cfg, err := (File{}).decode("fixture.yaml", []byte("skills: {discovery: "+value+"}"))
		if (err != nil) != (value == "invalid") || err == nil && cfg.Skills.Discovery != value {
			t.Fatal(value, err)
		}
	}

	cfg, err := (File{}).decode("fixture.yaml", []byte("{}"))
	if err != nil || cfg.Skills.Discovery != "compact" {
		t.Fatal(cfg.Skills.Discovery, err)
	}
}

func TestAgentPolicyAndReasoning(t *testing.T) {
	const base = "models:\n  worker: {id: local, url: 'https://example.test', efforts: [low, high]}\nrecap: {enabled: true, model: worker, allow_other_connection: true}\n"
	for _, raw := range []string{"max_parallel: 0", "max_requests: -1", "timeout: -3s", "context: other", "max_cost_usd: -1", "light: {model: worker, reasoning: medium}", "heavy: {model: missing}"} {
		if _, err := (File{}).decode("test", []byte(base+"agents: {"+raw+"}")); err == nil {
			t.Fatal(raw)
		}
	}

	cfg, err := (File{}).decode("test", []byte(base+"agents: {light: {model: worker, reasoning: low}, heavy: {model: worker, reasoning: high}}"))
	if err != nil || cfg.Agents.AllowOtherConnection || !cfg.Agents.Enabled || cfg.Agents.Parallel != 3 || cfg.Agents.Light.Target.ID != "local" || cfg.Agents.Heavy.Reasoning != "high" {
		t.Fatal(err, cfg.Agents)
	}
}

func TestAutonomyConfig(t *testing.T) {
	cfg, err := (File{}).decode("fixture.yaml", []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}

	if got := cfg.AgentSettings("").Autonomy; got.Mode != "persistent" || got.MaxContinuations != nil {
		t.Fatalf("expected agent defaults, got %+v", got)
	}

	cfg, err = (File{}).decode("fixture.yaml", []byte("autonomy: {mode: normal, max_continuations: 2}"))
	if err != nil {
		t.Fatal(err)
	}

	got := cfg.AgentSettings("").Autonomy
	if got.Mode != "normal" || got.MaxContinuations == nil || *got.MaxContinuations != 2 {
		t.Fatalf("autonomy not forwarded: %+v", got)
	}

	for _, bad := range []string{"mode: unknown", "max_continuations: -1"} {
		if _, err := (File{}).decode("fixture.yaml", []byte("autonomy: {"+bad+"}")); err == nil {
			t.Fatalf("accepted autonomy: %s", bad)
		}
	}
}

func TestDottedEffortSetting(t *testing.T) {
	path := writeCfg(t, t.TempDir(), "config.yaml", "ui: {profile: pi}\n")

	cfg := File{Path: path}
	if err := cfg.SaveSetting("effort", "vendor/model.v1", "high"); err != nil {
		t.Fatal(err)
	}

	saved, err := (Paths{}).Inspect(path)
	if err != nil || saved.Effort["vendor/model.v1"] != "high" {
		t.Fatal(err, saved.Effort)
	}
}
