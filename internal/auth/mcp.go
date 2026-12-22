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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"
)

func MCP(name, endpoint string) Profile { return Profile{Name: "mcp:" + name, Base: endpoint} }

type grant struct {
	Config oauth2.Config
	Token  *oauth2.Token
}

func (p Profile) oauthClient() *http.Client {
	return &http.Client{Transport: p.Transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (p Profile) MCPToken(ctx context.Context) (string, error) {
	path, err := p.path()
	if err != nil {
		return "", err
	}

	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}

	var access string

	err = p.lockedContext(ctx, func(path string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		var g grant
		if json.Unmarshal(data, &g) != nil || g.Token == nil {
			return errors.New("invalid MCP grant; log in again")
		}

		if !g.Token.Valid() {
			ctx = context.WithValue(ctx, oauth2.HTTPClient, p.oauthClient())

			token, err := g.Config.TokenSource(ctx, g.Token).Token()
			if err != nil {
				return errors.New("MCP refresh failed; log in again")
			}

			g.Token = token
			if err := save(path, g); err != nil {
				return err
			}
		}

		access = g.Token.AccessToken

		return nil
	})

	return access, err
}

// Allow OAuth discovery behind a same-origin reverse proxy. Check the first
// request too: a 301 or 303 can turn a credential-bearing POST into a GET.
func discoveryRedirect(req *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) > 4 {
		return http.ErrUseLastResponse
	}

	first := via[0]
	if first.Method != http.MethodGet || req.Method != http.MethodGet || first.URL.Scheme != "https" || req.URL.Scheme != "https" || req.URL.User != nil || !strings.EqualFold(first.URL.Host, req.URL.Host) || first.Header.Get("Authorization") != "" {
		return http.ErrUseLastResponse
	}

	return nil
}

// Only explicit login starts a loopback listener or opens an OAuth flow.
func (p Profile) MCPLogin(out io.Writer, connect func(sdk.OAuthHandler) error) error {
	port := 0

	if value := os.Getenv("TOKI_MCP_CALLBACK_PORT"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 65535 {
			return errors.New("TOKI_MCP_CALLBACK_PORT must be 1–65535")
		}

		port = n
	}

	l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}

	defer func() { _ = l.Close() }()

	return p.mcpLogin(l, out, connect, callbackPath)
}

func (p Profile) mcpLogin(l net.Listener, out io.Writer, connect func(sdk.OAuthHandler) error, path string) error {
	redirect := "http://" + l.Addr().String() + path
	meta := &oauthex.ClientRegistrationMetadata{ClientName: "Toki", RedirectURIs: []string{redirect}, GrantTypes: []string{"authorization_code", "refresh_token"}, TokenEndpointAuthMethod: "none"}

	var saved *grant

	stage := "MCP sign-in"

	var (
		callbackErr   error
		browserOpened bool
	)

	discovery := p.oauthClient()
	discovery.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := discoveryRedirect(req, via); err != nil {
			stage = "OAuth redirect blocked (only same-origin HTTPS metadata GETs allowed)"
			return err
		}

		stage = "OAuth metadata after redirect"

		return nil
	}

	h, err := sdk.NewAuthorizationCodeHandler(&sdk.AuthorizationCodeHandlerConfig{
		Client: discovery, RedirectURL: redirect, DynamicClientRegistrationConfig: &sdk.DynamicClientRegistrationConfig{Metadata: meta}, RequestRefreshToken: true, AcceptUnadvertisedIss: true,
		AuthorizationCodeFetcher: func(ctx context.Context, args *sdk.AuthorizationArgs) (*sdk.AuthorizationResult, error) {
			browserOpened = true
			stage = "OAuth browser callback"

			u, err := url.Parse(args.URL)
			if err != nil || u.Scheme != "https" || u.User != nil || u.Query().Get("state") == "" {
				return nil, errors.New("invalid MCP authorization URL")
			}

			fmt.Fprintf(out, "MCP callback: %s\n", l.Addr())

			q, err := p.callback(ctx, l, out, args.URL, u.Query().Get("state"), path)
			if err != nil {
				callbackErr = fmt.Errorf("MCP callback on %s: %w", l.Addr(), err)
				return nil, err
			}

			if q.Get("code") == "" || q.Get("error") != "" {
				callbackErr = errors.New("MCP login declined or missing authorization code")
				return nil, callbackErr
			}

			stage = "OAuth issuer validation or token exchange"

			return &sdk.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
		},
		NewTokenSource: func(ctx context.Context, cfg *oauth2.Config, token *oauth2.Token) (oauth2.TokenSource, error) {
			stage = "MCP session or tools/list after OAuth"
			saved = &grant{Config: *cfg, Token: token}

			return cfg.TokenSource(ctx, token), nil
		},
	})
	if err != nil {
		return err
	}

	if err := connect(h); err != nil {
		if callbackErr != nil {
			return callbackErr
		}

		// Some servers only register /callback. Retry once on the same
		// listener, never after the browser flow has started.
		var registration *oauthex.ClientRegistrationError
		if !browserOpened && path == callbackPath && errors.As(err, &registration) && registration.ErrorCode == "invalid_redirect_uri" {
			return p.mcpLogin(l, out, connect, "/callback")
		}

		return fmt.Errorf("%s: %w", stage, err)
	}

	if saved == nil {
		return errors.New("server did not request OAuth on initialize or tools/list")
	}

	return p.locked(func(path string) error { return save(path, saved) })
}
