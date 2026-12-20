// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

// Package proxyenv shares the proxy allowlist for child processes.
package proxyenv

import (
	"os"
	"slices"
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
