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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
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

	file, err := p.CachePath("work")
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

	cfg.LoadCatalogs()

	m := cfg.Models["fast"]
	if m.ContextWindow != 12345 || m.Efforts == nil {
		t.Fatal(m)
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

	cfg := config.File{Providers: map[string]config.Provider{"local": {BaseURL: server.URL + "/v1", Auth: "none", Discovery: true}}}
	if err := cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	if err := catalog(t.Context(), cfg, []string{"models", "local"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}

	a := agent.New(cfg.Models["local/coder:7b"], nil, "")
	if answer, err := a.Turn(t.Context(), "test"); err != nil || answer != "ok" {
		t.Fatal(answer, err)
	}
}

func TestListOnePreset(t *testing.T) {
	cfg := config.File{}
	if err := cfg.Prepare(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := catalog(t.Context(), cfg, []string{"models", "openai"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "openai/gpt-6.3-astra") || strings.Contains(out.String(), "openai-api/") {
		t.Fatal(out.String())
	}
}
