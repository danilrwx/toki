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

package auth

import (
	"bufio"
	"context"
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

	"golang.org/x/oauth2"
)

func TestLoginCallback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	p := Profile{Name: "openai", Base: OpenAI, ChatGPT: true}

	id, err := p.hostID(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if again, err := p.hostID(t.Context()); err != nil || again != id || !strings.HasPrefix(id, "urn:uuid:") {
		t.Fatal(again, err)
	}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()

	r, w := io.Pipe()
	defer func() { _ = r.Close() }()

	challenge := make(chan string, 1)

	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("client_id") != "issued-client" || r.FormValue("code") != "fixture-code" || r.FormValue("resource") != OpenAI || r.FormValue("redirect_uri") != redirectURI || oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != <-challenge {
			t.Error("invalid token exchange")
		}

		_, _ = fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","scope":"openid chatgpt.tokens.use.direct","id_token":"unused","expires_in":3600}`)
	}))
	defer token.Close()

	done := make(chan error, 1)

	go func() {
		c, err := p.authorize(ctx, listener, w, id, token.URL)
		_ = w.Close()

		if err == nil {
			err = p.locked(func(path string) error { return save(path, c) })
		}

		done <- err
	}()

	reader := bufio.NewReader(r)
	_, _ = reader.ReadString('\n')

	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}

	link, err := url.Parse(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}

	q := link.Query()
	if link.Host != "auth.openai.com" || q.Get("agent_name_hint") != "Toki" || q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || q.Get("ext_agent_host_id") != id {
		t.Fatal("wrong login URL")
	}

	challenge <- q.Get("code_challenge")

	for _, state := range []string{"wrong", q.Get("state")} {
		res, err := http.Get("http://" + listener.Addr().String() + callbackPath + "?code=fixture-code&client_id=issued-client&state=" + url.QueryEscape(state))
		if err != nil {
			t.Fatal(err)
		}

		// Drain the callback so the next request can reuse the connection.
		_, readErr := io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()

		if readErr != nil {
			t.Fatal(readErr)
		}

		if (res.StatusCode == 200) != (state != "wrong") {
			t.Fatal(res.StatusCode)
		}
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if key, err := p.Token(ctx); err != nil || key != "access" {
		t.Fatal("missing token", err)
	}

	path, _ := p.path()
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info, err)
	}

	if err := p.Logout(); err != nil {
		t.Fatal(err)
	}

	if key, err := p.Token(ctx); err != nil || key != "" {
		t.Fatal("logout failed", err)
	}
}

func TestCredentialBoundaries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TEST_KEY", "")

	p := Profile{Name: "fixture", Base: "https://example.test/v1", Env: "TEST_KEY"}
	if err := p.SaveKey("saved"); err != nil {
		t.Fatal(err)
	}

	if k, err := p.Token(t.Context()); err != nil || k != "saved" {
		t.Fatal(err)
	}

	p.Base += "/another"
	if k, err := p.Token(t.Context()); err != nil || k != "" {
		t.Fatal("key leaked")
	}

	t.Setenv("TEST_KEY", "override")

	if k, err := p.Token(t.Context()); err != nil || k != "override" {
		t.Fatal(err)
	}

	p.ChatGPT = true
	if _, err := p.Token(t.Context()); err == nil {
		t.Fatal("arbitrary OAuth target")
	}
}

func TestRefresh(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	p := Profile{Name: "openai", Base: OpenAI, ChatGPT: true}
	if err := p.locked(func(path string) error {
		return save(path, credential{Access: "expired", Client: "client", Refresh: "original"})
	}); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != "original" {
			t.Error("bad refresh")
		}

		_, _ = fmt.Fprint(w, `{"access_token":"fresh","refresh_token":"rotated","scope":"chatgpt.tokens.use.direct","expires_in":3600}`)
	}))
	defer server.Close()

	if token, err := p.token(t.Context(), server.URL); err != nil || token != "fresh" {
		t.Fatal(err)
	}

	path, _ := p.path()
	if c, err := read(path); err != nil || c.Refresh != "rotated" {
		t.Fatal("refresh not persisted", err)
	}

	if token, err := p.token(t.Context(), "invalid"); err != nil || token != "fresh" {
		t.Fatal("unnecessary refresh", err)
	}
}

func TestRefreshClockAndCancellation(t *testing.T) {
	t.Parallel()

	now := time.Unix(1600000000, 0)

	p := Profile{Name: "fixture", Base: OpenAI, ChatGPT: true, Dir: t.TempDir(), now: func() time.Time { return now }}
	if err := p.locked(func(path string) error {
		return save(path, credential{Access: "valid", Client: "client", Refresh: "original", Expires: now.Add(time.Hour).Unix()})
	}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { t.Error("unexpected request") }))
	defer srv.Close()

	if token, err := p.token(t.Context(), srv.URL); err != nil || token != "valid" {
		t.Fatal(err)
	}

	now = now.Add(59 * time.Minute)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := p.token(ctx, srv.URL); err == nil {
		t.Fatal("cancelled refresh succeeded")
	}

	path, _ := p.path()
	if cred, err := read(path); err != nil || cred.Refresh != "original" {
		t.Fatal("failed refresh replaced credentials")
	}
}
