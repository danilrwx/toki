// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

// Package proxyenv shares the proxy allowlist for child processes.
package proxyenv

import (
	"os"
	"slices"
	"strings"
)

var names = [...]string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy"}

func Contains(name string) bool { return slices.Contains(names[:], name) }

func Append(env []string) []string {
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}

	return env
}

// Override replaces inherited proxy addresses, keeping NO_PROXY exclusions.
func Override(env []string, proxy string) []string {
	if proxy == "" {
		return env
	}

	out := make([]string, 0, len(env)+4)
	for _, pair := range env {
		name, _, _ := strings.Cut(pair, "=")
		if !Contains(name) || name == "NO_PROXY" || name == "no_proxy" {
			out = append(out, pair)
		}
	}

	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		out = append(out, name+"="+proxy)
	}

	return out
}
