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
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOAuthRoundTrip(t *testing.T) {
	t.Setenv("TOKI_MCP_CALLBACK_PORT", "")

	for _, tc := range []struct{ challenge, path string }{
		{"initialize", "/auth/callback"},
		{"tools/list", "/auth/callback"},
		{"initialize", "/callback"},
		{"tools/list", "/callback"},
	} {
		t.Run(tc.challenge+tc.path, func(t *testing.T) {
			const endpoint = "/plugins/fixture/mcp-server/mcp"

			var registeredURI atomic.Value

			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				base := "https://" + r.Host

				w.Header().Set("Content-Type", "application/json")

				switch r.URL.Path {
				case endpoint:
					if r.Method != "POST" {
						w.WriteHeader(405)
						return
					}

					var req struct {
						ID     json.RawMessage
						Method string
					}
					if json.NewDecoder(r.Body).Decode(&req) != nil {
						w.WriteHeader(400)
						return
					}

					if r.Header.Get("Authorization") != "Bearer fixture" && (req.Method == tc.challenge || req.Method == "tools/list") {
						w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource`+endpoint+`"`)
						w.WriteHeader(401)

						return
					}

					switch req.Method {
					case "initialize":
						fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"fixture","version":"1"}}}`, req.ID)
					case "notifications/initialized":
						w.WriteHeader(202)
					case "tools/list":
						fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"ping","inputSchema":{"type":"object"}}]}}`, req.ID)
					default:
						t.Error("unexpected MCP operation")
						w.WriteHeader(400)
					}
				case "/.well-known/oauth-protected-resource" + endpoint:
					fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, base+endpoint, base)
				case "/.well-known/oauth-authorization-server":
					http.Redirect(w, r, "/plugins/fixture/mcp-server/.well-known/oauth-authorization-server", http.StatusMovedPermanently)
				case "/plugins/fixture/mcp-server/.well-known/oauth-authorization-server":
					fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":"%s/auth","token_endpoint":"%s/token","registration_endpoint":"%s/register","response_types_supported":["code"],"code_challenge_methods_supported":["S256"]}`, base, base, base, base)
				case "/register":
					var meta struct {
						Redirects []string `json:"redirect_uris"`
					}
					if json.NewDecoder(r.Body).Decode(&meta) != nil || len(meta.Redirects) != 1 {
						t.Error("invalid registration")
						w.WriteHeader(400)

						return
					}

					redirect, err := url.Parse(meta.Redirects[0])
					if err != nil || redirect.Path != tc.path {
						w.WriteHeader(400)
						_, _ = fmt.Fprint(w, `{"error":"invalid_redirect_uri","error_description":"private-fixture"}`)

						return
					}

					registeredURI.Store(meta.Redirects[0])
					w.WriteHeader(201)
					_, _ = fmt.Fprint(w, `{"client_id":"registered","token_endpoint_auth_method":"none"}`)
				case "/token":
					if r.FormValue("redirect_uri") != registeredURI.Load() || r.FormValue("code_verifier") == "" || r.FormValue("resource") != base+endpoint {
						t.Error("invalid token exchange")
					}

					_, _ = fmt.Fprint(w, `{"access_token":"fixture","token_type":"Bearer","expires_in":3600}`)
				default:
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			s := Server{URL: srv.URL + endpoint, authDir: t.TempDir(), transport: srv.Client().Transport}

			reader, writer := io.Pipe()
			defer func() { _ = reader.Close() }()

			done := make(chan error, 1)
			go func() { done <- s.Login(ctx, "loop", writer, nil); _ = writer.Close() }()

			scan := bufio.NewScanner(reader)
			for range 3 {
				if !scan.Scan() {
					t.Fatal("no OAuth URL", <-done)
				}
			}

			link, err := url.Parse(scan.Text())
			if err != nil {
				t.Fatal("invalid link")
			}

			q := link.Query()

			redirect, err := url.Parse(q.Get("redirect_uri"))
			if err != nil || q.Get("redirect_uri") != registeredURI.Load() || !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") || q.Get("code_challenge_method") != "S256" {
				t.Fatal("bad redirect or PKCE")
			}

			query := "?code=mock&state=" + url.QueryEscape(q.Get("state"))
			if tc.path == "/callback" {
				wrong, err := http.Get("http://" + redirect.Host + "/auth/callback" + query)
				if err != nil {
					t.Fatal(err)
				}

				// Drain the response so the valid callback can reuse the connection.
				_, readErr := io.Copy(io.Discard, wrong.Body)
				_ = wrong.Body.Close()

				if readErr != nil {
					t.Fatal(readErr)
				}

				if wrong.StatusCode != http.StatusBadRequest {
					t.Fatal("accepted unregistered callback path")
				}
			}

			res, err := http.Get(q.Get("redirect_uri") + query)
			if err != nil {
				t.Fatal("callback failed")
			}

			_ = res.Body.Close()

			if err := <-done; err != nil {
				t.Fatal(err)
			}

			if !s.OAuthSaved("loop") {
				t.Fatal("grant missing")
			}

			hub := New(Servers{"loop": s})
			defer hub.Close()

			text, err := hub.search(ctx, searchQuery{Server: "loop"})
			if err != nil || !strings.Contains(text, `"name":"mcp__loop__ping"`) {
				t.Fatal("could not reuse grant", err, text)
			}
		})
	}
}

func TestLoginDiagnostic(t *testing.T) {
	t.Setenv("TOKI_MCP_CALLBACK_PORT", "")

	for _, registration := range []bool{false, true} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			base := "https://" + r.Host

			w.Header().Set("Content-Type", "application/json")

			switch r.URL.Path {
			case "/mcp":
				if registration {
					w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/.well-known/oauth-protected-resource/mcp"`)
					w.WriteHeader(401)

					return
				}

				w.Header().Set("Location", base+"/private-fixture")
				w.WriteHeader(302)
			case "/.well-known/oauth-protected-resource/mcp":
				fmt.Fprintf(w, `{"resource":"%s/mcp","authorization_servers":[%q]}`, base, base)
			case "/.well-known/oauth-authorization-server":
				fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":"%s/auth","token_endpoint":"%s/token","registration_endpoint":"%s/register","response_types_supported":["code"],"code_challenge_methods_supported":["S256"]}`, base, base, base, base)
			case "/register":
				http.Error(w, "private-fixture", 400)
			default:
				t.Error("unexpected request")
				w.WriteHeader(404)
			}
		}))
		s := Server{URL: srv.URL + "/mcp", authDir: t.TempDir(), transport: srv.Client().Transport}
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		err := s.Login(ctx, "loop", io.Discard, nil)

		cancel()
		srv.Close()

		want := "MCP HTTP 302 (redirect blocked)"
		if registration {
			want = "client registration HTTP 400"
		}

		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "private-fixture") || strings.Contains(err.Error(), srv.URL) || strings.Contains(err.Error(), "run tk mcp login") || s.OAuthSaved("loop") {
			t.Fatal("wrong diagnostic", err)
		}
	}
}
