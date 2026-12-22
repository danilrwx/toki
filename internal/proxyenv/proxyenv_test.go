// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package proxyenv

import (
	"slices"
	"testing"
)

func TestContainsAndAppend(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy"} {
		if !Contains(name) {
			t.Fatalf("%s not recognized", name)
		}
	}

	for _, name := range []string{"PATH", "HOME", "http_proxyx", ""} {
		if Contains(name) {
			t.Fatalf("%s recognized", name)
		}
	}

	t.Setenv("HTTP_PROXY", "http://fixture")
	t.Setenv("NO_PROXY", "local")

	if got := Append([]string{"A=1"}); !slices.Contains(got, "HTTP_PROXY=http://fixture") || !slices.Contains(got, "NO_PROXY=local") || got[0] != "A=1" {
		t.Fatal(got)
	}
}

func TestOverrideKeepsExclusions(t *testing.T) {
	env := []string{"A=1", "HTTP_PROXY=http://old", "https_proxy=http://old", "NO_PROXY=local", "no_proxy=direct", "ALL_PROXY=socks://old", "PATH=/bin"}
	if got := Override(env, ""); !slices.Equal(got, env) {
		t.Fatal("empty proxy changed environment")
	}

	got := Override(env, "http://new:1")
	for _, pair := range []string{"A=1", "PATH=/bin", "NO_PROXY=local", "no_proxy=direct", "HTTP_PROXY=http://new:1", "HTTPS_PROXY=http://new:1", "http_proxy=http://new:1", "https_proxy=http://new:1"} {
		if !slices.Contains(got, pair) {
			t.Fatalf("missing %s in %v", pair, got)
		}
	}

	for _, pair := range got {
		if pair == "ALL_PROXY=socks://old" || pair == "http://old" {
			t.Fatalf("old proxy survived: %v", got)
		}
	}
}
