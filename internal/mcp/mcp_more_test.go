// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestServerValidateTable(t *testing.T) {
	valid := []Server{
		{Disabled: true},
		{Command: "/bin/echo", Type: "stdio", Env: map[string]string{"A": "1"}},
		{URL: "https://example.test/mcp", Type: "http"},
		{URL: "http://127.0.0.1:8080/mcp", Type: "streamable-http"},
	}
	for i, s := range valid {
		if err := s.validate(); err != nil {
			t.Fatalf("valid case %d: %v", i, err)
		}
	}

	invalid := []Server{
		{Command: "/bin/echo", URL: "https://example.test"},
		{Command: "/bin/echo", Headers: map[string]string{"A": "B"}},
		{Command: "/bin/echo", Type: "http"},
		{Command: "/bin/echo", Env: map[string]string{"": "x"}},
		{Command: "/bin/echo", Env: map[string]string{"A=B": "x"}},
		{URL: "http://example.test/mcp"},
		{URL: "https://user:pass@example.test/mcp"},
		{URL: "https://example.test/mcp#frag"},
		{URL: "https://"},
		{URL: "https://example.test/mcp", Type: "stdio"},
		{URL: "https://example.test/mcp", Args: []string{"x"}},
		{URL: "https://example.test/mcp", Env: map[string]string{"A": "1"}},
	}
	for i, s := range invalid {
		if err := s.validate(); err == nil {
			t.Fatalf("invalid case %d accepted: %+v", i, s)
		}
	}

	s := Server{URL: "https://example.test"}.WithProxy("http://127.0.0.1:1", nil)
	if s.proxy != "http://127.0.0.1:1" || s.URL != "https://example.test" {
		t.Fatal(s)
	}
}

func TestReadFileAndPluginValidation(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()

		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}

		return path
	}

	if servers, err := readFile(filepath.Join(dir, "none.yaml")); err != nil || servers != nil {
		t.Fatal(servers, err)
	}

	if _, err := readFile(dir); err == nil || !strings.Contains(err.Error(), "regular") {
		t.Fatal("directory manifest accepted")
	}

	big := write("big.yaml", strings.Repeat("x", 1<<20+1))
	if _, err := readFile(big); err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Fatal("oversized manifest accepted")
	}

	for _, bad := range []string{
		"servers: {a: {url: https://x.example/mcp}}\nmcpServers: {b: {url: https://y.example/mcp}}\n",
		"servers: {}\nmcpServers: {}\n",
		"servers: {bad name: {url: https://x.example/mcp}}\n",
		"servers: {a: {url: https://x.example/mcp, env: {A: b}}}\n",
		"servers: {a: {url: https://x.example/mcp}}\n---\nservers: {}\n",
		"servers: {a: {unknown: x}}\n",
		"mcpServers: {a: {url: 'http://example.test'}}\n",
		"servers: []\n",
	} {
		if _, err := readFile(write("bad.yaml", bad)); err == nil {
			t.Fatalf("accepted invalid manifest:\n%s", bad)
		}
	}

	if servers, err := readFile(write("good.yaml", "mcpServers:\n  a: {url: https://x.example/mcp}\n")); err != nil || len(servers) != 1 || servers["a"].URL == "" {
		t.Fatal(servers, err)
	}

	// Plugin prefers mcp.yaml over .mcp.json.
	pdir := filepath.Join(dir, "plugin")

	write("plugin/.mcp.json", `{"mcpServers":{"legacy":{"url":"https://legacy.example/mcp"}}}`)

	if servers, file, err := Plugin(pdir); err != nil || file != ".mcp.json" || len(servers) != 1 {
		t.Fatal(servers, file, err)
	}

	write("plugin/mcp.yaml", "servers:\n  native: {url: https://native.example/mcp}\n")

	if servers, file, err := Plugin(pdir); err != nil || file != "mcp.yaml" || len(servers) != 1 || servers["native"].URL == "" {
		t.Fatal(servers, file, err)
	}

	if servers, file, err := Plugin(filepath.Join(dir, "empty")); err != nil || file != "" || servers != nil {
		t.Fatal(servers, file, err)
	}

	if _, _, err := Plugin(write("broken/mcp.yaml", "servers: [bad\n")); err == nil {
		t.Fatal("broken plugin accepted")
	}
}

func TestWithPluginAndStagePlugin(t *testing.T) {
	root := t.TempDir()
	write := func(path, text string) {
		t.Helper()

		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("mcp.yaml", "servers:\n  local: {url: https://local.example/mcp}\n  disabled: {disabled: true}\n")
	write("plugins/alpha/mcp.yaml", "servers:\n  fromalpha: {url: https://alpha.example/mcp}\n")
	write("plugins/.hidden/mcp.yaml", "servers:\n  hidden: {url: https://hidden.example/mcp}\n")

	if err := os.MkdirAll(filepath.Join(root, "plugins", "empty"), 0o700); err != nil {
		t.Fatal(err)
	}

	staged := Servers{"fromstage": {URL: "https://stage.example/mcp"}}

	servers, err := WithPlugin(root, "stage", staged)
	if err != nil || len(servers) != 3 {
		t.Fatal(servers, err)
	}

	if servers["local"].Source != "mcp.yaml" || servers["fromalpha"].Source != "alpha" || servers["fromstage"].Source != "stage" || servers["local"].authDir == "" {
		t.Fatalf("wrong sources: %+v", servers)
	}

	if _, ok := servers["disabled"]; ok {
		t.Fatal("disabled server stayed")
	}

	if _, ok := servers["hidden"]; ok {
		t.Fatal("hidden plugin loaded")
	}

	// A group name equal to an existing plugin skips that plugin.
	servers, err = WithPlugin(root, "alpha", Servers{})
	if err != nil || len(servers) != 1 {
		t.Fatal(servers, err)
	}

	if _, ok := servers["fromalpha"]; ok {
		t.Fatal("skipped plugin was loaded")
	}

	// Conflicts between staged and a plugin are rejected.
	conflict := Servers{"fromalpha": {URL: "https://other.example/mcp"}}
	if _, err := WithPlugin(root, "stage", conflict); err == nil || !strings.Contains(err.Error(), "defined by") {
		t.Fatal(err)
	}
	// Duplicate between plugins is rejected.
	write("plugins/beta/mcp.yaml", "servers:\n  fromalpha: {url: https://beta.example/mcp}\n")

	if _, err := WithPlugin(root, "", nil); err == nil || !strings.Contains(err.Error(), "defined by") {
		t.Fatal("plugin conflict accepted")
	}

	_ = os.RemoveAll(filepath.Join(root, "plugins", "beta"))
	// Broken plugin propagates the manifest error.
	write("plugins/gamma/mcp.yaml", "servers: [bad\n")

	if _, err := WithPlugin(root, "", nil); err == nil {
		t.Fatal("broken plugin ignored")
	}

	_ = os.RemoveAll(filepath.Join(root, "plugins", "gamma"))

	// Local overrides a plugin with the same ID.
	write("mcp.yaml", "servers:\n  fromalpha: {url: https://override.example/mcp}\n")

	servers, err = WithPlugin(root, "", nil)
	if err != nil || servers["fromalpha"].URL != "https://override.example/mcp" || servers["fromalpha"].Source != "mcp.yaml" {
		t.Fatal(servers, err)
	}

	// Plugin read failure when plugins is a file.
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "plugins"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := WithPlugin(bad, "", nil); err == nil {
		t.Fatal("plugins file accepted")
	}

	// StagePlugin validates conflicts and moves the manifest on success.
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "plugins"), 0o700); err != nil {
		t.Fatal(err)
	}

	clone := filepath.Join(base, "plugins", "new")
	stage := filepath.Join(base, "stage")

	if err := os.MkdirAll(clone, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(clone, "mcp.yaml"), []byte("servers:\n  a: {url: https://a.example/mcp}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	found, err := StagePlugin(base, "new", clone, stage)
	if err != nil || !found {
		t.Fatal(found, err)
	}

	if _, err := os.Stat(filepath.Join(stage, "mcp.yaml")); err != nil {
		t.Fatal("manifest not moved", err)
	}

	if _, err := os.Stat(filepath.Join(clone, "mcp.yaml")); !os.IsNotExist(err) {
		t.Fatal("manifest copied instead of moved")
	}

	emptyClone, emptyStage := filepath.Join(base, "empty"), filepath.Join(base, "empty-stage")
	_ = os.MkdirAll(emptyClone, 0o700)

	_ = os.MkdirAll(emptyStage, 0o700)
	if found, err := StagePlugin(base, "empty", emptyClone, emptyStage); err != nil || found {
		t.Fatal(found, err)
	}

	missingStageClone := filepath.Join(base, "lost-stage")
	_ = os.MkdirAll(missingStageClone, 0o700)

	_ = os.WriteFile(filepath.Join(missingStageClone, "mcp.yaml"), []byte("servers:\n  b: {url: https://b.example/mcp}\n"), 0o600)
	if _, err := StagePlugin(base, "lost", missingStageClone, filepath.Join(base, "no-such-stage")); err == nil {
		t.Fatal("missing stage accepted")
	}

	if err := os.MkdirAll(filepath.Join(base, "plugins", "conflict"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(base, "plugins", "conflict", "mcp.yaml"), []byte("servers:\n  a: {url: https://a.example/mcp}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cc := filepath.Join(base, "plugins", "other")
	_ = os.MkdirAll(cc, 0o700)

	_ = os.WriteFile(filepath.Join(cc, "mcp.yaml"), []byte("servers:\n  a: {url: https://other.example/mcp}\n"), 0o600)
	if _, err := StagePlugin(base, "new", cc, emptyStage); err == nil {
		t.Fatal("staged conflict accepted")
	}
}

func TestDefinitionsAndPrepareErrors(t *testing.T) {
	empty := New(Servers{})
	if defs := empty.Definitions(); defs != nil {
		t.Fatal(defs)
	}

	if _, err := empty.Prepare("tool_search", `{"server":"x"}`); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatal(err)
	}

	tools := New(Servers{
		"beta":  {URL: "https://b.example/mcp", Description: strings.Repeat("B", 200)},
		"alpha": {URL: "https://a.example/mcp"},
	})

	defs := tools.Definitions()
	if len(defs) != 2 || defs[0].Name != "tool_search" || defs[1].Name != "tool_call" || !strings.Contains(defs[0].Description, "alpha; beta: BBB") || !strings.Contains(defs[0].Description, strings.Repeat("B", 120)) || strings.Contains(defs[0].Description, strings.Repeat("B", 121)) {
		t.Fatal(defs[0])
	}

	if _, err := tools.Prepare("unknown", `{}`); err == nil || !strings.Contains(err.Error(), "use tool_search") {
		t.Fatal(err)
	}

	if _, err := tools.Prepare("tool_search", `{"server":"missing"}`); err == nil || !strings.Contains(err.Error(), "unknown MCP server") {
		t.Fatal(err)
	}

	for _, raw := range []string{`{}`, `{"server":"alpha","extra":1}`, `{"server":"alpha"}{}`, `not-json`} {
		if _, err := tools.Prepare("tool_search", raw); err == nil {
			t.Fatalf("accepted search args %s", raw)
		}
	}

	for _, raw := range []string{`{}`, `{"name":"x"}`, `{"name":"x","arguments":[]}`, `{"name":"x","arguments":{}}`} {
		if _, err := tools.Prepare("tool_call", raw); err == nil {
			t.Fatalf("accepted call args %s", raw)
		}
	}

	if _, err := tools.Prepare("tool_call", `{"name":"missing","arguments":{}}`); err == nil || !strings.Contains(err.Error(), "not loaded") {
		t.Fatal(err)
	}

	if err := (Server{}).Logout("fixture"); err != nil {
		t.Fatal("logout without grant", err)
	}
}

func TestExpandAndHeaders(t *testing.T) {
	t.Setenv("FIXTURE_VAR", "value")

	if got, err := expand("${FIXTURE_VAR}"); err != nil || got != "value" {
		t.Fatal(got, err)
	}

	if _, err := expand("${MISSING_FIXTURE_VAR_XYZ}"); err == nil || !strings.Contains(err.Error(), "MISSING_FIXTURE_VAR_XYZ") {
		t.Fatal(err)
	}

	h := headers{values: http.Header{"X": {"y"}}, base: rtFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: r.Header.Clone(), Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})}
	req, _ := http.NewRequest("GET", "https://example.test", nil)

	res, err := h.RoundTrip(req)
	if err != nil || res.Header.Get("X") != "y" {
		t.Fatal(err, res)
	}

	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()

	_, err = Server{URL: "https://example.test", Headers: map[string]string{"X": "${MISSING_HEADER_VAR_XYZ}"}}.connect(t.Context(), "x", nil)
	if err == nil || !strings.Contains(err.Error(), "MISSING_HEADER_VAR_XYZ") {
		t.Fatal(err)
	}

	_, err = Server{Command: "echo", Env: map[string]string{"X": "${MISSING_ENV_VAR_XYZ}"}}.connect(t.Context(), "x", nil)
	if err == nil || !strings.Contains(err.Error(), "MISSING_ENV_VAR_XYZ") {
		t.Fatal(err)
	}
}

func TestLoginRejectsUnsafeServer(t *testing.T) {
	ctx := t.Context()
	for _, s := range []Server{{URL: "http://127.0.0.1/mcp"}, {URL: "https://example.test", Headers: map[string]string{"Authorization": "x"}}, {URL: "https://example.test", Command: "/bin/echo"}} {
		if err := s.Login(ctx, "x", io.Discard, nil); err == nil {
			t.Fatalf("unsafe login accepted: %+v", s)
		}
	}
}

func TestLoginTraceBranches(t *testing.T) {
	cases := []struct {
		name string
		req  func() *http.Request
		res  *http.Response
		err  error
		want string
	}{
		{"delete", func() *http.Request { return mustReq("DELETE", "https://example.test/x", "") }, &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}, nil, ""},
		{"resource", func() *http.Request {
			return mustReq("GET", "https://example.test/.well-known/oauth-protected-resource/x", "")
		}, &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}, nil, "resource metadata HTTP 200"},
		{"issuer", func() *http.Request {
			return mustReq("GET", "https://example.test/.well-known/oauth-authorization-server", "")
		}, &http.Response{StatusCode: 302, Body: io.NopCloser(strings.NewReader(""))}, nil, "issuer metadata HTTP 302"},
		{"token", func() *http.Request {
			r := mustReq("POST", "https://example.test/token", "")
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			return r
		}, &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(""))}, nil, "token exchange HTTP 400"},
		{"registration", func() *http.Request { return mustReq("POST", "https://example.test/register", "") }, &http.Response{StatusCode: 302, Body: io.NopCloser(strings.NewReader(""))}, nil, "client registration HTTP 302 (redirect blocked)"},
		{"html", func() *http.Request { return mustReq("GET", "https://example.test/mcp", "") }, &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(""))}, nil, "HTML instead of protocol data"},
		{"timeout", func() *http.Request { return mustReq("GET", "https://example.test/x", "") }, nil, context.DeadlineExceeded, "timeout"},
		{"cancelled", func() *http.Request { return mustReq("GET", "https://example.test/x", "") }, nil, context.Canceled, "cancelled"},
		{"dns", func() *http.Request { return mustReq("GET", "https://example.test/x", "") }, nil, &net.DNSError{Err: "no such host"}, "DNS error"},
		{"tls", func() *http.Request { return mustReq("GET", "https://example.test/x", "") }, nil, &tls.CertificateVerificationError{}, "TLS certificate rejected"},
		{"network", func() *http.Request { return mustReq("GET", "https://example.test/x", "") }, nil, errors.New("boom"), "network error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := &loginTrace{base: rtFunc(func(*http.Request) (*http.Response, error) { return tc.res, tc.err })}

			res, _ := tr.RoundTrip(tc.req())
			if res != nil && res.Body != nil {
				_ = res.Body.Close()
			}

			if tc.name == "delete" {
				if len(tr.steps) != 0 {
					t.Fatalf("DELETE must not be recorded: %v", tr.steps)
				}

				return
			}

			if len(tr.steps) != 1 || !strings.Contains(tr.steps[0], tc.want) {
				t.Fatalf("steps=%v want %s", tr.steps, tc.want)
			}

			if tc.err != nil && !strings.Contains(tr.describe(tc.err).Error(), tc.want) {
				t.Fatal(tr.describe(tc.err))
			}
		})
	}

	tr := &loginTrace{}
	if tr.describe(nil) != nil || tr.describe(errors.New("plain")) == nil {
		t.Fatal("describe without steps changed the error")
	}

	tr2 := &loginTrace{base: rtFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	for range 25 {
		res, err := tr2.RoundTrip(mustReq("GET", "https://example.test/x", ""))
		if err != nil || res == nil || res.Body == nil {
			t.Fatal("round trip failed", err)
		}

		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
	}

	if len(tr2.steps) != 16 {
		t.Fatalf("trace not bounded: %d", len(tr2.steps))
	}
}

func mustReq(method, url, body string) *http.Request {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		panic(err)
	}

	return req
}
