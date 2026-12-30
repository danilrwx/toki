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

package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/auth"
	"github.com/danilrwx/toki/internal/proxyenv"
	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

type headers struct {
	values http.Header
	base   http.RoundTripper
}

func (h headers) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for k, v := range h.values {
		req.Header[k] = v
	}

	if h.base == nil {
		h.base = http.DefaultTransport
	}

	return h.base.RoundTrip(req)
}

func expand(value string) (string, error) {
	var err error

	text := os.Expand(value, func(name string) string {
		v, ok := os.LookupEnv(name)
		if !ok {
			err = fmt.Errorf("missing MCP environment variable %q", name)
		}

		return v
	})

	return text, err
}

func (s Server) connect(ctx context.Context, name string, login sdkauth.OAuthHandler) (*sdk.ClientSession, error) {
	var transport sdk.Transport

	if s.Command != "" {
		cmd := exec.Command(s.Command, s.Args...)
		cmd.Dir = s.dir

		cmd.Env = proxyenv.Append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "LANG=C.UTF-8"})

		cmd.Env = proxyenv.Override(cmd.Env, s.proxy)
		for k, v := range s.Env {
			value, err := expand(v)
			if err != nil {
				return nil, err
			}

			cmd.Env = append(cmd.Env, k+"="+value)
		}

		transport = &sdk.CommandTransport{Command: cmd, TerminateDuration: time.Second}
	} else {
		h := http.Header{}

		for k, v := range s.Headers {
			value, err := expand(v)
			if err != nil {
				return nil, err
			}

			h.Set(k, value)
		}

		if login == nil && h.Get("Authorization") == "" {
			token, err := s.profile(name).MCPToken(ctx)
			if err != nil {
				return nil, err
			}

			if token != "" {
				h.Set("Authorization", "Bearer "+token)
			}
		}

		client := &http.Client{Transport: headers{values: h, base: s.transport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		transport = &sdk.StreamableClientTransport{Endpoint: s.URL, HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1, OAuthHandler: login}
	}

	client := sdk.NewClient(&sdk.Implementation{Name: "toki", Version: "dev"}, nil)

	session, err := client.Connect(ctx, transport, &sdk.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		if s.Command != "" {
			return nil, fmt.Errorf("MCP %s: stdio connection failed; check command and environment", name)
		}

		if login != nil {
			return nil, loginError(err, "initialize failed")
		}

		return nil, fmt.Errorf("MCP %s: connection failed; check endpoint or run tk mcp login %s", name, name)
	}

	return session, nil
}

// Preserve only the registration code needed for retry, never server text.
func loginError(err error, message string) error {
	var registration *oauthex.ClientRegistrationError
	if errors.As(err, &registration) && registration.ErrorCode == "invalid_redirect_uri" {
		return &oauthex.ClientRegistrationError{ErrorCode: registration.ErrorCode}
	}

	return errors.New(message)
}

func (s Server) Login(ctx context.Context, name string, out io.Writer, openURL func(context.Context, string)) error {
	if !strings.HasPrefix(s.URL, "https://") || len(s.Headers) != 0 {
		return errors.New("MCP OAuth needs an HTTPS server without static headers")
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	tr := &loginTrace{base: s.transport}
	if tr.base == nil {
		tr.base = http.DefaultTransport
	}

	// Leave the SDK's default discovery transport intact (it checks IPs).
	profile := s.profile(name)

	profile.OpenURL = openURL
	if profile.Transport != nil {
		profile.Transport = tr
	}

	s.transport = tr
	err := profile.MCPLogin(out, func(h sdkauth.OAuthHandler) error {
		cs, err := s.connect(ctx, name, h)
		if err != nil {
			return err
		}

		defer func() { _ = cs.Close() }()
		// Some servers accept initialize anonymously and challenge only tools/list.
		// Do not call a tool or persist a grant until listing actually succeeds.
		if _, err := cs.ListTools(ctx, nil); err != nil {
			return loginError(err, "MCP tools/list failed during sign-in")
		}

		return nil
	})

	return tr.describe(err)
}

func (s Server) Logout(name string) error { return s.profile(name).Logout() }

func (s Server) profile(name string) auth.Profile {
	p := auth.MCP(name, s.URL)
	p.Dir = s.authDir
	p.Transport = s.transport

	return p
}

// OAuthSaved is a local presence check, not an entitlement check.
func (s Server) OAuthSaved(name string) bool { return s.profile(name).Saved() }
