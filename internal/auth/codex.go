// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"strings"

	"golang.org/x/oauth2"
)

const (
	codexClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
	codexTokenURL = "https://auth.openai.com/oauth/token"
	codexRedirect = "http://localhost:1455" + callbackPath
)

func (p Profile) authorizeCodex(ctx context.Context, l net.Listener, out io.Writer, endpoint, state, verifier string) (credential, error) {
	cfg := oauth2.Config{ClientID: codexClientID, RedirectURL: codexRedirect, Endpoint: oauth2.Endpoint{AuthURL: "https://auth.openai.com/oauth/authorize"}, Scopes: []string{"openid", "profile", "email", "offline_access"}}
	link := cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("id_token_add_organizations", "true"), oauth2.SetAuthURLParam("codex_cli_simplified_flow", "true"), oauth2.SetAuthURLParam("originator", "toki"))

	q, err := p.callback(ctx, l, out, link, state, callbackPath)
	if err != nil {
		return credential{}, err
	}

	if q.Get("error") != "" || q.Get("code") == "" {
		return credential{}, errors.New("OpenAI Codex login declined or incomplete")
	}

	return p.exchange(ctx, endpoint, url.Values{"grant_type": {"authorization_code"}, "client_id": {codexClientID}, "code": {q.Get("code")}, "code_verifier": {verifier}, "redirect_uri": {codexRedirect}})
}

type codexTokenClaims struct {
	Exp  int64 `json:"exp"`
	Auth struct {
		Account string `json:"chatgpt_account_id"`
	} `json:"https://api.openai.com/auth"`
}

// Claims supply request metadata only. The server authenticates the token.
func codexClaims(token string) (codexTokenClaims, error) {
	var claims codexTokenClaims

	_, rest, _ := strings.Cut(token, ".")

	payload, _, ok := strings.Cut(rest, ".")
	if !ok || len(payload) > 64<<10 {
		return claims, errors.New("invalid OpenAI Codex token claims")
	}

	data, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(data, &claims) != nil || !validAccountHeader(claims.Auth.Account) {
		return claims, errors.New("invalid OpenAI Codex token claims")
	}

	return claims, nil
}

func validAccountHeader(id string) bool {
	return id != "" && len(id) <= 256 && strings.IndexFunc(id, func(r rune) bool { return r <= ' ' || r > '~' }) < 0
}

func CodexAccountID(token string) (string, error) {
	claims, err := codexClaims(token)
	return claims.Auth.Account, err
}
