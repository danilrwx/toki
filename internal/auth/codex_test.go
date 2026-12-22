// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestCodexExchangeAndRefresh(t *testing.T) {
	now := time.Unix(1600000000, 0)
	first := "header." + base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, `{"exp":%d,"https://api.openai.com/auth":{"chatgpt_account_id":"fixture"}}`, now.Unix()+3600)) + ".signature"
	next := "header." + base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, `{"exp":%d,"https://api.openai.com/auth":{"chatgpt_account_id":"fixture"}}`, now.Unix()+7200)) + ".signature"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("resource") != "" || r.FormValue("client_id") != codexClientID {
			t.Error("Codex OAuth form mixed with direct access")
		}

		switch r.FormValue("grant_type") {
		case "authorization_code":
			_, _ = fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"fixture-refresh"}`, first)
		case "refresh_token":
			if r.FormValue("refresh_token") != "fixture-refresh" {
				t.Error("wrong refresh credential")
			}

			_, _ = fmt.Fprintf(w, `{"access_token":%q}`, next)
		default:
			t.Error("unexpected OAuth grant")
		}
	}))
	defer srv.Close()

	p := Profile{Name: "test", ChatGPT: true, Base: Codex, Dir: t.TempDir(), now: func() time.Time { return now }}

	c, err := p.exchange(t.Context(), srv.URL, url.Values{"client_id": {codexClientID}, "grant_type": {"authorization_code"}})
	if err != nil || c.Access != first || c.Expires != now.Unix()+3600 {
		t.Fatal("invalid Codex exchange", err)
	}

	if err := p.locked(func(path string) error { return save(path, c) }); err != nil {
		t.Fatal(err)
	}

	if key, err := p.refresh(t.Context(), srv.URL, first); err != nil || key != next {
		t.Fatal("invalid Codex refresh", err)
	}

	if id, err := CodexAccountID(next); err != nil || id != "fixture" {
		t.Fatal("invalid account metadata", err)
	}

	path, err := p.path()
	if err != nil {
		t.Fatal(err)
	}

	if c, err := read(path); err != nil || c.Refresh != "fixture-refresh" {
		t.Fatal("unrotated refresh credential lost", err)
	}

	p.Base = OpenAI
	if p.Saved() {
		t.Fatal("direct login reused Codex credentials")
	}
}

func TestCodexBrowserCallback(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()

	challenges := make(chan string, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("client_id") != codexClientID || r.FormValue("code") != "fixture" || r.FormValue("redirect_uri") != codexRedirect || oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != <-challenges {
			t.Error("Codex OAuth exchange mismatch")
		}

		access := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"fixture"}}`)) + ".signature"
		_, _ = fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"fixture-refresh","expires_in":3600}`, access)
	}))
	defer srv.Close()

	done := make(chan struct{})

	p := Profile{Base: Codex, ChatGPT: true, OpenURL: func(_ context.Context, raw string) {
		defer close(done)

		link, err := url.Parse(raw)
		if err != nil {
			t.Error("invalid Codex authorize URL")
			return
		}

		q := link.Query()
		if link.Host != "auth.openai.com" || link.Path != "/oauth/authorize" || q.Get("client_id") != codexClientID || q.Get("redirect_uri") != codexRedirect || q.Get("resource") != "" || q.Get("code_challenge_method") != "S256" {
			t.Error("unexpected Codex authorization")
		}

		challenges <- q.Get("code_challenge")

		_, port, _ := net.SplitHostPort(listener.Addr().String())
		for _, state := range []string{"wrong", q.Get("state")} {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+listener.Addr().String()+callbackPath+"?code=fixture&state="+url.QueryEscape(state), nil)
			if err != nil {
				t.Error(err)
				return
			}

			req.Host = net.JoinHostPort("localhost", port)

			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Error(err)
				return
			}

			_, _ = io.Copy(io.Discard, res.Body)

			_ = res.Body.Close()
			if (res.StatusCode == http.StatusOK) != (state != "wrong") {
				t.Errorf("unexpected callback status %d", res.StatusCode)
			}
		}
	}}
	if _, err := p.authorize(ctx, listener, io.Discard, "", srv.URL); err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
