package auth

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/auth"
)

func TestMCPLogin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "https://" + r.Host

		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource/mcp":
			_, _ = fmt.Fprintf(w, `{"resource":"%s/mcp","authorization_servers":[%q]}`, base, base)
		case "/.well-known/oauth-authorization-server":
			_, _ = fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":"%s/auth","token_endpoint":"%s/token","registration_endpoint":"%s/register","response_types_supported":["code"],"code_challenge_methods_supported":["S256"]}`, base, base, base, base)
		case "/register":
			w.WriteHeader(201)
			_, _ = io.WriteString(w, `{"client_id":"registered","token_endpoint_auth_method":"none"}`)
		case "/token":
			if r.FormValue("client_id") != "registered" || r.FormValue("code_verifier") == "" || r.FormValue("resource") != base+"/mcp" {
				t.Error("invalid OAuth exchange")
			}

			_, _ = io.WriteString(w, `{"access_token":"fixture-access","refresh_token":"fixture-refresh","token_type":"Bearer","expires_in":3600}`)
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})

	srv := httptest.NewTLSServer(handler)
	defer srv.Close()

	old := oauthClient

	oauthClient = srv.Client()
	defer func() { oauthClient = old }()

	p := MCP("fixture", srv.URL+"/mcp")

	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()

	done := make(chan error, 1)

	go func() {
		defer func() { _ = writer.Close() }()

		done <- p.MCPLogin(writer, func(h sdk.OAuthHandler) error {
			req := httptest.NewRequest("POST", p.Base, nil)
			res := &http.Response{StatusCode: 401, Header: http.Header{}, Body: http.NoBody, Request: req}
			res.Header.Set("WWW-Authenticate", `Bearer resource_metadata="`+srv.URL+`/.well-known/oauth-protected-resource/mcp"`)

			return h.Authorize(ctx, req, res)
		})
	}()

	scan := bufio.NewScanner(reader)
	scan.Scan()

	if !scan.Scan() {
		t.Fatal(<-done)
	}

	link, err := url.Parse(scan.Text())
	if err != nil {
		t.Fatal(err)
	}

	q := link.Query()
	if !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") || q.Get("code_challenge_method") != "S256" {
		t.Fatal("wrong MCP login URL")
	}

	res, err := http.Get(q.Get("redirect_uri") + "?code=fixture&state=" + url.QueryEscape(q.Get("state")))
	if err != nil {
		t.Fatal(err)
	}

	_ = res.Body.Close()

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if key, err := p.MCPToken(ctx); err != nil || key != "fixture-access" {
		t.Fatal("missing MCP grant", err)
	}

	if key, err := MCP("fixture", srv.URL+"/other").MCPToken(ctx); err != nil || key != "" {
		t.Fatal("MCP grant crossed endpoints")
	}

	if err := p.Logout(); err != nil {
		t.Fatal(err)
	}

	if key, err := p.MCPToken(ctx); err != nil || key != "" {
		t.Fatal("logout failed")
	}
}
