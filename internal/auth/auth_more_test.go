// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/auth"
	"golang.org/x/oauth2"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestMCPLoginRejectsBadPortAndBusyPort(t *testing.T) {
	for _, value := range []string{"0", "65536", "abc", "-1"} {
		t.Setenv("TOKI_MCP_CALLBACK_PORT", value)

		if err := MCP("loop", "https://fixture.invalid/mcp").MCPLogin(io.Discard, nil); err == nil || !strings.Contains(err.Error(), "TOKI_MCP_CALLBACK_PORT") {
			t.Fatalf("accepted port %q: %v", value, err)
		}
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	port := ln.Addr().(*net.TCPAddr).Port
	t.Setenv("TOKI_MCP_CALLBACK_PORT", fmt.Sprint(port))

	if err := MCP("loop", "https://fixture.invalid/mcp").MCPLogin(io.Discard, nil); err == nil {
		t.Fatal("busy port accepted")
	}
}

func TestMCPLoginConnectOutcomes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TOKI_MCP_CALLBACK_PORT", "")

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	p := MCP("fixture", "https://fixture.invalid/mcp")
	if err := p.mcpLogin(ln, io.Discard, func(sdk.OAuthHandler) error { return errors.New("connect failed") }, callbackPath); err == nil || !strings.Contains(err.Error(), "MCP sign-in") {
		t.Fatal(err)
	}

	if err := p.mcpLogin(ln, io.Discard, func(sdk.OAuthHandler) error { return nil }, callbackPath); err == nil || !strings.Contains(err.Error(), "did not request OAuth") {
		t.Fatal(err)
	}

	if err := p.mcpLogin(ln, failingWriter{}, func(sdk.OAuthHandler) error { return nil }, "/callback"); err == nil || !strings.Contains(err.Error(), "did not request OAuth") {
		t.Fatal(err)
	}
}

func TestMCPTokenRefreshAndInvalidGrant(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TOKI_MCP_CALLBACK_PORT", "")

	fresh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != "old-refresh" {
			t.Error("unexpected refresh form", r.FormValue("grant_type"))
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"access_token":"fresh-access","token_type":"Bearer","expires_in":3600}`)
	}))
	defer fresh.Close()

	p := MCP("fixture", "https://fixture.invalid/mcp")
	cfg := oauth2.Config{ClientID: "client", Endpoint: oauth2.Endpoint{TokenURL: fresh.URL}}
	token := &oauth2.Token{AccessToken: "expired", RefreshToken: "old-refresh", Expiry: time.Now().Add(-time.Hour)}

	if err := p.locked(func(path string) error { return save(path, grant{Config: cfg, Token: token}) }); err != nil {
		t.Fatal(err)
	}

	got, err := p.MCPToken(t.Context())
	if err != nil || got != "fresh-access" {
		t.Fatal(got, err)
	}
	// The refreshed token is persisted and reused without another request.
	if got, err := p.MCPToken(t.Context()); err != nil || got != "fresh-access" {
		t.Fatal("refresh result not persisted", got, err)
	}

	// Invalid grant JSON is rejected without overwriting.
	if err := p.locked(func(path string) error {
		return save(path, map[string]any{"token": "not-a-token"})
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := p.MCPToken(t.Context()); err == nil || !strings.Contains(err.Error(), "invalid MCP grant") {
		t.Fatal(err)
	}

	// Refresh failure reports a bounded error and keeps the old grant.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"SECRET"}`)
	}))
	defer bad.Close()

	cfg.Endpoint.TokenURL = bad.URL
	expired := &oauth2.Token{AccessToken: "expired", RefreshToken: "old-refresh", Expiry: time.Now().Add(-time.Hour)}

	if err := p.locked(func(path string) error { return save(path, grant{Config: cfg, Token: expired}) }); err != nil {
		t.Fatal(err)
	}

	if _, err := p.MCPToken(t.Context()); err == nil || !strings.Contains(err.Error(), "MCP refresh failed") || strings.Contains(err.Error(), "SECRET") {
		t.Fatal(err)
	}
}

func TestMCPTokenWithoutCredentials(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	p := MCP("none", "https://fixture.invalid/mcp")
	if tok, err := p.MCPToken(t.Context()); err != nil || tok != "" {
		t.Fatal(tok, err)
	}
}

func TestCallbackValidationAndCancellation(t *testing.T) {
	p := Profile{Name: "openai", Base: OpenAI, ChatGPT: true}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	out := io.Discard
	done := make(chan struct {
		q   url.Values
		err error
	}, 1)

	go func() {
		// Host mismatch is validated against the listener address; pick a valid link.
		link := "https://auth.openai.com/auth"

		q, err := p.callback(ctx, ln, out, link, "STATE", "/callback")
		done <- struct {
			q   url.Values
			err error
		}{q, err}
	}()

	base := "http://" + ln.Addr().String()

	badRequests := []struct{ method, path, host, query string }{
		{"POST", "/callback", ln.Addr().String(), "state=STATE&code=c"},
		{"GET", "/wrong", ln.Addr().String(), "state=STATE&code=c"},
		{"GET", "/callback", "evil.invalid", "state=STATE&code=c"},
		{"GET", "/callback", ln.Addr().String(), "state=WRONG&code=c"},
	}
	for _, tc := range badRequests {
		req, err := http.NewRequest(tc.method, base+tc.path+"?"+tc.query, nil)
		if err != nil {
			t.Fatal(err)
		}

		if tc.host != "" {
			req.Host = tc.host
		}

		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}

		_ = res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s %s accepted: %d", tc.method, tc.path, res.StatusCode)
		}
	}

	// A valid callback receives the query.
	res, err := http.Get(base + "/callback?state=STATE&code=code")
	if err != nil {
		t.Fatal(err)
	}

	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatal(res.StatusCode)
	}

	got := <-done
	if got.err != nil || got.q.Get("code") != "code" {
		t.Fatal(got.q, got.err)
	}

	_ = ln.Close()

	// A second callback after the listener is shut down is not delivered.
	res, err = http.Get(base + "/callback?state=STATE&code=second")
	if err == nil {
		_ = res.Body.Close()

		t.Fatal("second callback served after completion")
	}
}

func TestCallbackDuplicateAndErrors(t *testing.T) {
	p := Profile{Name: "openai", Base: OpenAI, ChatGPT: true}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	// Failing output stops before serving callbacks.
	if _, err := p.callback(t.Context(), ln, failingWriter{}, "https://auth.openai.com", "STATE", "/callback"); err == nil {
		t.Fatal("writer failure ignored")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := p.callback(ctx, ln, io.Discard, "https://auth.openai.com", "STATE", "/callback"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAuthorizeIncompleteCallback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	p := Profile{Name: "openai", Base: OpenAI, ChatGPT: true}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	r, w := io.Pipe()
	defer func() { _ = r.Close() }()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	done := make(chan error, 1)

	go func() {
		_, err := p.authorize(ctx, ln, w, "device", "http://127.0.0.1:1/token")
		_ = w.Close()

		done <- err
	}()

	line := make([]byte, 4096)

	n, err := r.Read(line)
	if err != nil {
		t.Fatal(err)
	}
	// Read until the URL line arrives.
	var buf bytes.Buffer
	buf.Write(line[:n])

	for !strings.Contains(buf.String(), "https://auth.openai.com") && !strings.Contains(buf.String(), "\n") {
		n, err := r.Read(line)
		if err != nil {
			t.Fatal(err)
		}

		buf.Write(line[:n])
	}

	var link string

	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.HasPrefix(l, "https://auth.openai.com") {
			link = l
		}
	}

	if link == "" {
		// Wait for the remaining bytes from the second line.
		rest, _ := io.ReadAll(io.LimitReader(r, 4096))
		for _, l := range strings.Split(string(rest), "\n") {
			if strings.HasPrefix(l, "https://auth.openai.com") {
				link = l
			}
		}
	}

	if link == "" {
		t.Fatal("no authorization link")
	}

	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}

	res, err := http.Get("http://" + ln.Addr().String() + callbackPath + "?state=" + url.QueryEscape(u.Query().Get("state")) + "&error=denied")
	if err != nil {
		t.Fatal(err)
	}

	_ = res.Body.Close()

	if err := <-done; err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatal(err)
	}
}

func TestExchangeValidation(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"status", 500, "{}", "HTTP 500"},
		{"malformed", 200, "{", "invalid OpenAI token"},
		{"missing access", 200, `{"refresh_token":"r","id_token":"i","scope":"chatgpt.tokens.use.direct","expires_in":10}`, "invalid OpenAI token"},
		{"missing refresh", 200, `{"access_token":"a","id_token":"i","scope":"chatgpt.tokens.use.direct","expires_in":10}`, "invalid OpenAI token"},
		{"missing expiry", 200, `{"access_token":"a","refresh_token":"r","id_token":"i","scope":"chatgpt.tokens.use.direct"}`, "invalid OpenAI token"},
		{"missing scope", 200, `{"access_token":"a","refresh_token":"r","id_token":"i","scope":"other","expires_in":10}`, "invalid OpenAI token"},
		{"missing id token", 200, `{"access_token":"a","refresh_token":"r","scope":"chatgpt.tokens.use.direct","expires_in":10}`, "invalid OpenAI token"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.FormValue("resource") != OpenAI {
					t.Error("missing resource")
				}

				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()

			p := Profile{Name: "openai", Base: OpenAI, ChatGPT: true}
			if _, err := p.exchange(t.Context(), srv.URL, url.Values{"grant_type": {"authorization_code"}}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v want %q", err, tc.want)
			}
		})
	}

	// Refresh response does not require an id_token.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"a","refresh_token":"r","scope":"other offline_access chatgpt.tokens.use.direct","expires_in":10}`)
	}))
	defer srv.Close()

	p := Profile{Name: "openai", Base: OpenAI, ChatGPT: true, now: func() time.Time { return time.Unix(1000, 0) }}

	c, err := p.exchange(t.Context(), srv.URL, url.Values{"grant_type": {"refresh_token"}, "client_id": {"c"}})
	if err != nil || c.Access != "a" || c.Client != "c" || c.Expires != 1010 {
		t.Fatal(c, err)
	}

	if _, err := p.exchange(t.Context(), "https://bad\nhost", url.Values{}); err == nil {
		t.Fatal("invalid endpoint accepted")
	}
}

func TestOpenAILoginFailures(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := (Profile{ChatGPT: true, Base: "https://evil.invalid"}).Login(t.Context(), io.Discard); err == nil {
		t.Fatal("wrong ChatGPT base accepted")
	}

	if err := (Profile{ChatGPT: false, Base: OpenAI}).Login(t.Context(), io.Discard); err == nil {
		t.Fatal("non-ChatGPT profile logged in")
	}

	// Host ID cannot be created when the storage path is a file.
	dir := t.TempDir()
	bad := Profile{Name: "openai", Base: OpenAI, ChatGPT: true, Dir: dir}

	path, err := bad.path()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(path+".block", 0o700); err != nil {
		t.Fatal(err)
	}
	// Make the config directory unwritable to exercise hostID/save errors.
	if info, err := os.Stat(dir); err == nil && info.Mode().Perm()&0o200 != 0 && os.Geteuid() != 0 {
		if err := os.Chmod(dir, 0o500); err == nil {
			defer func() { _ = os.Chmod(dir, 0o700) }()

			if _, err := bad.hostID(t.Context()); err == nil {
				t.Fatal("hostID succeeded in unwritable dir")
			}
		}
	}
}

func TestSaveAndLogoutErrors(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	p := Profile{Name: "fixture", Base: "https://example.test", Env: "KEY"}
	if err := p.SaveKey("x"); err != nil {
		t.Fatal("SaveKey failed", err)
	}

	_ = os.RemoveAll(t.TempDir())
	if err := (Profile{Name: "chat", Base: "https://example.test", ChatGPT: true}).SaveKey("x"); err == nil {
		t.Fatal("ChatGPT saved API key")
	}

	if err := p.SaveKey(""); err == nil {
		t.Fatal("empty key accepted")
	}

	if err := p.Logout(); err != nil {
		t.Fatal("logout missing grant", err)
	}
}

func TestCallbackServeFailure(t *testing.T) {
	p := Profile{Name: "openai", Base: OpenAI, ChatGPT: true}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := p.callback(t.Context(), ln, io.Discard, "https://auth.openai.com", "STATE", "/callback"); err == nil {
		t.Fatal("closed listener reported success")
	}
}

func TestMCPTokenSaveFailure(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	fresh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"access_token":"fresh-access","token_type":"Bearer","expires_in":3600}`)
	}))
	defer fresh.Close()

	p := MCP("fixture", "https://fixture.invalid/mcp")
	cfg := oauth2.Config{ClientID: "client", Endpoint: oauth2.Endpoint{TokenURL: fresh.URL}}
	token := &oauth2.Token{AccessToken: "expired", RefreshToken: "old-refresh", Expiry: time.Now().Add(-time.Hour)}

	if err := p.locked(func(path string) error { return save(path, grant{Config: cfg, Token: token}) }); err != nil {
		t.Fatal(err)
	}

	path, _ := p.path()
	// Replace the grant file with a directory so saving the rotated token fails.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := p.MCPToken(t.Context()); err == nil {
		t.Fatal("refresh saved over a directory")
	}
}

func TestPathResolutionWithoutHome(t *testing.T) {
	t.Setenv("HOME", "")

	p := MCP("fixture", "https://fixture.invalid/mcp")
	if _, err := p.MCPToken(t.Context()); err == nil {
		t.Fatal("missing home accepted")
	}

	if p.Saved() {
		t.Fatal("saved without home")
	}

	if _, err := p.Token(t.Context()); err == nil {
		t.Fatal("token without home")
	}

	if err := p.SaveKey("key"); err == nil {
		t.Fatal("save without home")
	}
}
