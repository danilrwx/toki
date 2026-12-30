// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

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

	"github.com/danilrwx/toki/internal/diag"
)

func TestDiagnosticLogInPrintMode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TEST_KEY", "fixture")
	t.Chdir(t.TempDir())

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"SECRET-ANSWER"}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`)
	}))
	defer server.Close()

	dir := filepath.Join(home, ".config", "toki")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	cfg := fmt.Sprintf(`{"models":{"work":{"url":%q,"key_env":"TEST_KEY","id":"mock"}}}`, server.URL)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()

	var out, log bytes.Buffer
	if err := Run(t.Context(), []string{"--config", filepath.Join(dir, "config.json"), "-p", "--model", "work", "SECRET-PROMPT"}, "dev", in, &out, &log); err != nil {
		t.Fatal(err)
	}

	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(cache, "toki", "diag.jsonl")

	data, readErr := os.ReadFile(path)
	if !diag.Available {
		if !os.IsNotExist(readErr) {
			t.Fatal("production build wrote diagnostic logs")
		}

		return
	}

	if readErr != nil {
		t.Fatal(readErr)
	}

	if out.String() != "SECRET-ANSWER\n" || log.Len() != 0 {
		t.Fatalf("diagnostics contaminated user output: out=%q log=%q", out.String(), log.String())
	}

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("diagnostic log mode = %v, %v", info.Mode().Perm(), err)
	}

	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil || dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("diagnostic dir mode = %v, %v", dirInfo.Mode().Perm(), err)
	}

	text := string(data)
	if !strings.Contains(text, `"event":"turn.start"`) || !strings.Contains(text, `"event":"request.done"`) || !strings.Contains(text, `"outcome":"ok"`) {
		t.Fatal(text)
	}

	firstLines := len(strings.Split(strings.TrimSpace(text), "\n"))

	out.Reset()
	log.Reset()

	if err := Run(t.Context(), []string{"--config", filepath.Join(dir, "config.json"), "-p", "--model", "work", "SECOND-SECRET"}, "dev", in, &out, &log); err != nil {
		t.Fatal(err)
	}

	data, readErr = os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}

	if got := len(strings.Split(strings.TrimSpace(string(data)), "\n")); got <= firstLines {
		t.Fatalf("second run did not append diagnostics: before=%d after=%d", firstLines, got)
	}

	if strings.Contains(string(data), "SECOND-SECRET") || strings.Contains(out.String(), "SECOND-SECRET") && out.String() != "SECRET-ANSWER\n" {
		t.Fatal("user text leaked or output contaminated")
	}

	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("invalid JSONL %q: %v", line, err)
		}

		if strings.Contains(line, "SECRET-PROMPT") || strings.Contains(line, "SECRET-ANSWER") {
			t.Fatalf("diagnostic leaked content: %s", line)
		}
	}
}

func diagCLIConfig(t *testing.T, serverURL string) (string, string) {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TEST_KEY", "fixture")

	dir := filepath.Join(home, ".config", "toki")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	cfg := fmt.Sprintf(`{"models":{"work":{"url":%q,"key_env":"TEST_KEY","id":"mock"}}}`, serverURL)

	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	return path, dir
}

func TestDiagnosticLogToolAndCheckpoint(t *testing.T) {
	path, _ := diagCLIConfig(t, "http://127.0.0.1")
	t.Chdir(t.TempDir())

	_ = path
	calls := 0

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)

		calls++
		if calls == 1 {
			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo SECRET-BASH\"}"}}]}}]}`)
			return
		}

		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"SECRET-ANSWER"}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`)
	}))
	defer server.Close()

	_ = server

	// Recreate config pointing to the live server.
	home := os.Getenv("HOME")
	dir := filepath.Join(home, ".config", "toki")
	cfg := fmt.Sprintf(`{"autonomy":{"mode":"normal"},"models":{"work":{"url":%q,"key_env":"TEST_KEY","id":"mock"}}}`, server.URL)

	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()

	var out, log bytes.Buffer
	if err := Run(t.Context(), []string{"--config", cfgPath, "-p", "--model", "work", "run tool"}, "dev", in, &out, &log); err != nil {
		t.Fatal(err)
	}

	if out.String() != "SECRET-ANSWER\n" {
		t.Fatalf("unexpected output %q", out.String())
	}

	if !diag.Available {
		return
	}

	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(cache, "toki", "diag.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	text := string(data)
	for _, want := range []string{
		`"event":"turn.start"`, `"event":"request.start"`, `"event":"request.done"`,
		`"event":"checkpoint.done"`, `"point":"before_tool"`, `"event":"tool.start"`, `"tool":"bash"`,
		`"event":"tool.done"`, `"outcome":"ok"`, `"event":"journal.commit"`, `"event":"turn.done"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s in diagnostic log:\n%s", want, text)
		}
	}

	if strings.Contains(text, "SECRET-ANSWER") || strings.Contains(text, "SECRET-BASH") || strings.Contains(text, "SECRET-COMMAND") {
		t.Fatalf("diagnostic log leaked content:\n%s", text)
	}

	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("invalid JSONL %q: %v", line, err)
		}
	}
}

func TestDiagnosticLogFailedRequestHasNoSuccess(t *testing.T) {
	t.Chdir(t.TempDir())

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"code":"invalid_request_error","message":"SECRET-SERVER-TEXT"}}`)
	}))
	defer server.Close()

	cfgPath, _ := diagCLIConfig(t, server.URL)

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()

	var out, log bytes.Buffer

	err = Run(t.Context(), []string{"--config", cfgPath, "-p", "--model", "work", "SECRET-PROMPT"}, "dev", in, &out, &log)
	if err == nil {
		t.Fatal("expected failed request")
	}

	if out.Len() != 0 {
		t.Fatalf("failed request wrote stdout: %q", out.String())
	}

	if !diag.Available {
		return
	}

	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(cache, "toki", "diag.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	text := string(data)
	if !strings.Contains(text, `"event":"request.done"`) || !strings.Contains(text, `"outcome":"failed"`) || !strings.Contains(text, `"event":"turn.done"`) {
		t.Fatalf("missing failure diagnostics:\n%s", text)
	}

	if strings.Contains(text, `"outcome":"ok"`) || strings.Contains(text, `"event":"tool.start"`) || strings.Contains(text, `"event":"journal.commit"`) {
		t.Fatalf("failed request logged success:\n%s", text)
	}

	if strings.Contains(text, "SECRET-SERVER-TEXT") || strings.Contains(text, "SECRET-PROMPT") {
		t.Fatalf("diagnostics leaked text:\n%s", text)
	}
}

func TestDiagnosticUnavailableCacheDoesNotBreakCLI(t *testing.T) {
	t.Chdir(t.TempDir())

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"answer"}}]}`)
	}))
	defer server.Close()

	cfgPath, _ := diagCLIConfig(t, server.URL)
	// Make the cache path a regular file so diagnostic file creation fails.
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Dir(cache), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(cache, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()

	var out, log bytes.Buffer
	if err := Run(t.Context(), []string{"--config", cfgPath, "-p", "--model", "work", "hello"}, "dev", in, &out, &log); err != nil {
		t.Fatal("diagnostic failure broke CLI:", err)
	}

	if out.String() != "answer\n" {
		t.Fatalf("unexpected output %q", out.String())
	}

	if logs, err := os.Stat(cache); err != nil || logs.Mode().IsDir() {
		t.Fatal("cache fixture changed")
	}
}
