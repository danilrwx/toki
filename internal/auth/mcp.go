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
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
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

	err = p.locked(func(path string) error {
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

// Only explicit login starts a loopback listener or opens an OAuth flow.
func (p Profile) MCPLogin(out io.Writer, connect func(sdk.OAuthHandler) error) error {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer func() { _ = l.Close() }()

	redirect := "http://" + l.Addr().String() + callbackPath
	meta := &oauthex.ClientRegistrationMetadata{ClientName: "Toki", RedirectURIs: []string{redirect}, GrantTypes: []string{"authorization_code", "refresh_token"}, TokenEndpointAuthMethod: "none"}

	var saved *grant

	h, err := sdk.NewAuthorizationCodeHandler(&sdk.AuthorizationCodeHandlerConfig{
		Client: p.oauthClient(), RedirectURL: redirect, DynamicClientRegistrationConfig: &sdk.DynamicClientRegistrationConfig{Metadata: meta}, RequestRefreshToken: true, AcceptUnadvertisedIss: true,
		AuthorizationCodeFetcher: func(ctx context.Context, args *sdk.AuthorizationArgs) (*sdk.AuthorizationResult, error) {
			u, err := url.Parse(args.URL)
			if err != nil || u.Scheme != "https" || u.User != nil || u.Query().Get("state") == "" {
				return nil, errors.New("invalid MCP authorization URL")
			}

			q, err := callback(ctx, l, out, args.URL, u.Query().Get("state"))
			if err != nil {
				return nil, err
			}

			if q.Get("code") == "" || q.Get("error") != "" {
				return nil, errors.New("MCP login declined")
			}

			return &sdk.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
		},
		NewTokenSource: func(ctx context.Context, cfg *oauth2.Config, token *oauth2.Token) (oauth2.TokenSource, error) {
			saved = &grant{Config: *cfg, Token: token}
			return cfg.TokenSource(ctx, token), nil
		},
	})
	if err != nil {
		return err
	}

	if err := connect(h); err != nil {
		return err
	}

	if saved == nil {
		return errors.New("server did not request OAuth")
	}

	return p.locked(func(path string) error { return save(path, saved) })
}
