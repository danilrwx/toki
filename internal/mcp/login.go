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
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
)

// The SDK can probe several metadata locations and fall back to another
// issuer. Record only the steps and status codes, never URLs, bodies or headers.
type loginTrace struct {
	base  http.RoundTripper
	mu    sync.Mutex
	steps []string
}

func (tr *loginTrace) RoundTrip(req *http.Request) (*http.Response, error) {
	step := "MCP"

	switch {
	case req.Method == http.MethodDelete:
		return tr.base.RoundTrip(req)
	case req.Method == http.MethodGet:
		step = "issuer metadata"
		if strings.Contains(req.URL.Path, "oauth-protected-resource") {
			step = "resource metadata"
		}
	case strings.HasPrefix(req.Header.Get("Content-Type"), "application/x-www-form-urlencoded"):
		step = "token exchange"
	case req.Header.Get("MCP-Protocol-Version") == "" && !strings.Contains(req.Header.Get("Accept"), "text/event-stream"):
		step = "client registration"
	}

	resp, err := tr.base.RoundTrip(req)

	var (
		dns  *net.DNSError
		cert *tls.CertificateVerificationError
	)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		step += " timeout"
	case errors.Is(err, context.Canceled):
		step += " cancelled"
	case errors.As(err, &dns):
		step += " DNS error"
	case errors.As(err, &cert):
		step += " TLS certificate rejected"
	case err != nil:
		step += " network error"
	default:
		step += fmt.Sprintf(" HTTP %d", resp.StatusCode)
		if resp.StatusCode >= 300 && resp.StatusCode < 400 && req.Method != http.MethodGet {
			step += " (redirect blocked)"
		}

		if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
			step += " (HTML instead of protocol data)"
		}
	}

	tr.mu.Lock()
	if len(tr.steps) < 16 {
		tr.steps = append(tr.steps, step)
	}
	tr.mu.Unlock()

	return resp, err
}

func (tr *loginTrace) describe(err error) error {
	tr.mu.Lock()
	defer tr.mu.Unlock()

	if err == nil || len(tr.steps) == 0 {
		return err
	}

	return fmt.Errorf("%w [%s]", err, strings.Join(tr.steps, " → "))
}
