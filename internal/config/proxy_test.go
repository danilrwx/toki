// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxyConfig(t *testing.T) {
	const address = "http://127.0.0.1:2080"
	for _, proxy := range []string{"", address} {
		for _, pass := range []string{"", "true", "false"} {
			data := "http_proxy: '" + proxy + "'\n"
			if pass != "" {
				data += "http_proxy_pass_to_bash: " + pass + "\n"
			}

			cfg, err := (File{}).decode("fixture", []byte(data))
			if err != nil {
				t.Fatal(err)
			}

			want := proxy
			if pass == "false" {
				want = ""
			}

			settings := cfg.AgentSettings("")
			if settings.Bash.HTTPProxy != want || (settings.Transport == nil) != (proxy == "") || cfg.Providers["openai"].Profile("openai").Transport != settings.Transport {
				t.Fatal("wrong proxy settings", pass)
			}
		}
	}

	for _, raw := range []string{"http://fixture@", "ftp://fixture@host", "http://fixture@host:99999", "https://host/?fixture", "http://fixture@%"} {
		if _, err := proxyTransport(raw); err == nil || strings.Contains(err.Error(), "fixture") {
			t.Fatal("invalid proxy accepted or disclosed")
		}
	}
}

func TestProxyRouting(t *testing.T) {
	t.Setenv("NO_PROXY", "direct.invalid")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !r.URL.IsAbs() || r.URL.Host != "target.invalid" {
			t.Error("unexpected proxy request")
		}

		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	tr, err := proxyTransport(srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	client := http.Client{Transport: tr}

	res, err := client.Get("http://target.invalid/")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusNoContent {
		t.Fatal(res.StatusCode)
	}

	for _, host := range []string{"localhost", "127.0.0.1", "direct.invalid", "target.invalid"} {
		req, err := http.NewRequest(http.MethodGet, "https://"+host, nil)
		if err != nil {
			t.Fatal(err)
		}

		u, err := tr.(*http.Transport).Proxy(req)
		if err != nil || (host == "target.invalid") != (u != nil) || u != nil && u.String() != srv.URL {
			t.Fatal("wrong proxy for", host)
		}
	}
}
