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
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

const (
	authorizeURL = "https://auth.openai.com/api/accounts/authorize"
	tokenURL     = "https://auth.openai.com/api/accounts/oauth/token"
	callbackAddr = "127.0.0.1:1455"
	callbackPath = "/auth/callback"
	redirectURI  = "http://" + callbackAddr + callbackPath
	directScope  = "chatgpt.tokens.use.direct"
)

func (p Profile) hostID(ctx context.Context) (string, error) {
	var id string

	err := p.lockedContext(ctx, func(path string) error {
		file := filepath.Join(filepath.Dir(path), "device.json")

		data, err := os.ReadFile(file)
		if err == nil {
			return json.Unmarshal(data, &id)
		}

		if !errors.Is(err, os.ErrNotExist) {
			return err
		}

		var b [16]byte
		rand.Read(b[:])
		b[6] = b[6]&15 | 64
		b[8] = b[8]&63 | 128
		id = fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])

		return save(file, id)
	})

	return id, err
}

func (p Profile) validOpenAIBase() bool { return p.Base == OpenAI || p.Base == Codex }

func (p Profile) tokenEndpoint() string {
	if p.Base == Codex {
		return codexTokenURL
	}

	return tokenURL
}

func (p Profile) Login(ctx context.Context, out io.Writer) error {
	if !p.ChatGPT || !p.validOpenAIBase() {
		return errors.New("invalid ChatGPT profile")
	}

	var id string

	if p.Base != Codex {
		var err error

		id, err = p.hostID(ctx)
		if err != nil {
			return err
		}
	}

	listener, err := net.Listen("tcp4", callbackAddr)
	if err != nil {
		return fmt.Errorf("cannot listen for OpenAI login on %s: %w", callbackAddr, err)
	}

	defer func() { _ = listener.Close() }()

	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	c, err := p.authorize(ctx, listener, out, id, p.tokenEndpoint())
	if err != nil {
		return err
	}

	return p.lockedContext(ctx, func(path string) error { return save(path, c) })
}

func (p Profile) authorize(ctx context.Context, l net.Listener, out io.Writer, id, endpoint string) (credential, error) {
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	if p.Base == Codex {
		return p.authorizeCodex(ctx, l, out, endpoint, state, verifier)
	}

	cfg := oauth2.Config{ClientID: "dynamic_agent_client", RedirectURL: redirectURI, Endpoint: oauth2.Endpoint{AuthURL: authorizeURL}, Scopes: []string{"openid", "profile", "email", "offline_access", "resource.invoke", directScope}}
	link := cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("resource", OpenAI), oauth2.SetAuthURLParam("agent_name_hint", "Toki"), oauth2.SetAuthURLParam("ext_agent_host_id", id), oauth2.SetAuthURLParam("nonce", oauth2.GenerateVerifier()))

	q, err := p.callback(ctx, l, out, link, state, callbackPath)
	if err != nil {
		return credential{}, err
	}

	if q.Get("error") != "" || q.Get("client_id") == "" || q.Get("code") == "" {
		return credential{}, errors.New("OpenAI login declined or incomplete")
	}

	return p.exchange(ctx, endpoint, url.Values{"grant_type": {"authorization_code"}, "client_id": {q.Get("client_id")}, "code": {q.Get("code")}, "code_verifier": {verifier}, "redirect_uri": {redirectURI}})
}

func (p Profile) callback(ctx context.Context, l net.Listener, out io.Writer, link, state, path string) (url.Values, error) {
	result := make(chan url.Values, 1)

	host := l.Addr().String()
	if p.Base == Codex {
		_, port, err := net.SplitHostPort(host)
		if err != nil {
			return nil, err
		}

		host = net.JoinHostPort("localhost", port)
	}

	srv := http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")

		q := r.URL.Query()
		if r.Method != "GET" || r.Host != host || r.URL.Path != path || q.Get("state") != state {
			http.Error(w, "Invalid callback", 400)
			return
		}

		select {
		case result <- q:
			_, _ = io.WriteString(w, "Return to Toki to check sign-in.")
		default:
			http.Error(w, "Already received", http.StatusConflict)
		}
	})}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(l) }()

	if p.OpenURL != nil {
		browserCtx, cancel := context.WithCancel(ctx)
		defer cancel()

		go p.OpenURL(browserCtx, link)
	}

	if _, err := fmt.Fprintf(out, "Open this URL in your browser within 5 minutes:\n%s\n", link); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-failed:
		return nil, err
	case q := <-result:
		return q, nil
	}
}

func (p Profile) exchange(ctx context.Context, endpoint string, form url.Values) (credential, error) {
	if p.Base != Codex {
		form.Set("resource", OpenAI)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return credential{}, err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := p.oauthClient()

	res, err := client.Do(req)
	if err != nil {
		return credential{}, err
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != 200 {
		return credential{}, fmt.Errorf("OpenAI token exchange: HTTP %d; try /login again", res.StatusCode)
	}

	var t struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		ID      string `json:"id_token"`
		Scope   string
		Expires int64 `json:"expires_in"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t) != nil || t.Access == "" {
		return credential{}, errors.New("invalid OpenAI token response")
	}

	if p.Base == Codex {
		if t.Refresh == "" {
			t.Refresh = form.Get("refresh_token")
		}

		claims, err := codexClaims(t.Access)
		if err != nil || t.Refresh == "" {
			return credential{}, errors.New("incomplete OpenAI Codex credentials")
		}

		expires := claims.Exp
		if t.Expires > 0 {
			expires = p.clock().Unix() + t.Expires
		}

		if expires <= p.clock().Unix() {
			return credential{}, errors.New("OpenAI Codex returned an expired token")
		}

		return credential{Access: t.Access, Refresh: t.Refresh, Client: codexClientID, Expires: expires}, nil
	}

	if t.Refresh == "" || t.Expires <= 0 || !slices.Contains(strings.Fields(t.Scope), directScope) || form.Get("grant_type") == "authorization_code" && t.ID == "" {
		return credential{}, errors.New("invalid OpenAI token or missing ChatGPT direct access grant")
	}

	return credential{Access: t.Access, Refresh: t.Refresh, Client: form.Get("client_id"), Expires: p.clock().Unix() + t.Expires}, nil
}
