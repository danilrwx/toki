// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/http/httpproxy"

	"github.com/danilrwx/toki/internal/mcp"
)

func proxyTransport(raw string) (http.RoundTripper, error) {
	if raw == "" {
		return nil, nil
	}

	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || strings.ContainsAny(raw, "?#") || (u.Path != "" && u.Path != "/") || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("http_proxy: expected a proxy URL without a path, query or fragment")
	}

	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, errors.New("http_proxy: expected http, https, socks5 or socks5h")
	}

	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return nil, errors.New("http_proxy: invalid port")
		}
	}
	// Only inherit exclusions. The explicit proxy is not a CGI request header.
	resolve := (&httpproxy.Config{HTTPProxy: raw, HTTPSProxy: raw, NoProxy: httpproxy.FromEnvironment().NoProxy}).ProxyFunc()
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = func(r *http.Request) (*url.URL, error) { return resolve(r.URL) }

	return tr, nil
}

func (cfg File) LoadServers(root string) (mcp.Servers, error) {
	servers, err := mcp.Load(root)
	if err != nil {
		return nil, err
	}

	for name, s := range servers {
		servers[name] = s.WithProxy(cfg.HTTPProxy, cfg.Transport)
	}

	return servers, nil
}
