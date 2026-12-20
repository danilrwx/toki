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
	"bytes"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danilrwx/toki/internal/agent"
)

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

	cfg := File{Providers: map[string]Provider{"fixture": {BaseURL: server.URL, Discovery: true, Auth: "none", Models: map[string]agent.Model{"d": {ContextWindow: 2048}}}}, Aliases: map[string]string{"main": "fixture/a"}}
	if err := cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	p := cfg.Providers["fixture"]
	if _, err := p.listModels(t.Context(), "fixture", true, io.Discard); err != nil {
		t.Fatal(err)
	}

	path, err := p.CachePath("fixture")
	if err != nil {
		t.Fatal(err)
	}

	if data, err := os.ReadFile(path); err != nil || bytes.Contains(data, []byte("do-not-save")) {
		t.Fatal("wrong cached metadata", err)
	}

	cfg.LoadCatalogs()

	for name, want := range map[string]int{"main": 512000, "fixture/a": 512000, "fixture/b": 128000, "fixture/c": 0, "fixture/d": 2048} {
		if got := cfg.Models[name].ContextWindow; got != want {
			t.Errorf("%s: %d != %d", name, got, want)
		}
	}

	stale := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}

	cfg.LoadCatalogs()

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

	cfg := File{Providers: map[string]Provider{"gateway-fixture": {BaseURL: srv.URL, Auth: "none", Discovery: true}}, Aliases: map[string]string{"cheap": "gateway-fixture/priced"}}
	if err := cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	p := cfg.Providers["gateway-fixture"]
	if _, err := p.listModels(t.Context(), "gateway-fixture", true, io.Discard); err != nil {
		t.Fatal(err)
	}

	selected, _, err := cfg.SelectModel("cheap")
	if err != nil || selected.Prices == nil || selected.Prices.Input != .15 || *selected.Prices.Cached != .003 || selected.Prices.Reference {
		t.Fatal(selected.Prices, err)
	}

	cfg.LoadCatalogs()

	if cfg.Models["gateway-fixture/ids-only"].Prices != nil || cfg.Models["gateway-fixture/unitless"].Prices != nil {
		t.Fatal("guessed tariff")
	}

	manual := cfg.Models["cheap"]
	manual.Prices = &agent.Prices{Input: 10, Output: 20}

	cfg.Models["cheap"] = manual
	if got, _, err := cfg.SelectModel("cheap"); err != nil || got.Prices.Input != 10 {
		t.Fatal("overwrote explicit rates", err)
	}

	pth, err := p.CachePath("gateway-fixture")
	if err != nil {
		t.Fatal(err)
	}

	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(pth, old, old); err != nil {
		t.Fatal(err)
	}

	cfg.LoadCatalogs()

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

	if p := ReferencePrices(agent.Model{ID: "gpt-6.2-sol", ChatGPT: true}); p == nil || !p.Reference || p.Above != 272000 {
		t.Fatal(p)
	}

	for _, m := range []agent.Model{{ID: "gpt-6.2-sol", Provider: "team"}, {ID: "gpt-6.2-sol", Provider: "openai-api", URL: "https://fixture.invalid/responses"}, {ID: "unlisted", ChatGPT: true}} {
		if ReferencePrices(m) != nil {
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

	cfg := File{Providers: map[string]Provider{"native-fixture": {API: anthropicAPI, BaseURL: srv.URL + "/v1", KeyEnv: "NATIVE_FIXTURE_KEY", Discovery: true, Models: map[string]agent.Model{"fixture-model": {MaxOutputTokens: 8192}}}}}
	if err := cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	p := cfg.Providers["native-fixture"]

	catalog, err := p.listModels(t.Context(), "native-fixture", true, io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	cfg.addCatalog("native-fixture", catalog)

	model, _, err := cfg.SelectModel("native-fixture/fixture-model")
	if err != nil || p.Auth != "x-api-key" || !model.Anthropic || model.AnthropicBearer || model.Responses || model.MaxOutputTokens != 8192 || model.URL != srv.URL+"/v1/messages" {
		t.Fatal(model, err)
	}

	p.Auth = "bearer"
	if m := p.model("native-fixture", "fixture-model"); !m.AnthropicBearer {
		t.Fatal("gateway bearer mode lost")
	}
}
