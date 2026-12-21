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

package agent

import (
	"slices"
	"testing"
)

func TestBashSSHAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TOKI_TEST_PRIVATE", "not for bash")

	a := &Agent{}

	for _, sock := range []string{"/tmp/mock agent.sock", ""} {
		t.Setenv("SSH_AUTH_SOCK", sock)
		got, err := a.bash(t.Context(), `test -z "${TOKI_TEST_PRIVATE+x}" && printf '%s' "${SSH_AUTH_SOCK-absent}"`)

		want := sock
		if want == "" {
			want = "absent"
		}

		if err != nil || got.String() != "exit 0\n"+want {
			t.Fatal("unexpected Bash environment", err)
		}
	}
}

func TestBashEnv(t *testing.T) {
	parent := []string{"PATH=/bin", "HOME=/home", "LANG=fr", "SSH_AUTH_SOCK=/sock", "GOFLAGS=-mod=readonly", "GOPRIVATE=private", "TEST_TOKEN=fake", "EMPTY=", "TOKI_OUTPUT=/old"}
	for _, tc := range []struct {
		policy BashEnv
		want   []string
	}{
		{BashEnv{}, []string{"LANG=C.UTF-8", "PATH=/bin", "HOME=/home", "SSH_AUTH_SOCK=/sock"}},
		{BashEnv{Inherit: "none"}, []string{}},
		{BashEnv{Inherit: "none", Allow: []string{"GO*", "EMPTY"}, Deny: []string{"GOPRIVATE"}}, []string{"GOFLAGS=-mod=readonly", "EMPTY="}},
		{BashEnv{Inherit: "minimal", Allow: []string{"LANG"}, Deny: []string{"SSH_*"}}, []string{"PATH=/bin", "HOME=/home", "LANG=fr"}},
		{BashEnv{Inherit: "all", Deny: []string{"*_TOKEN"}}, slices.Concat(parent[:6], parent[7:8])},
	} {
		if err := tc.policy.Validate(); err != nil {
			t.Fatal(err)
		}

		got := tc.policy.build(parent, "")
		if got == nil || !slices.Equal(got, tc.want) {
			t.Fatalf("%+v: %q", tc.policy, got)
		}
	}
}

func TestBashEnvIsolation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TEST_ALLOWED", "ok")
	t.Setenv("TEST_PRIVATE", "fixture")
	t.Setenv("TOKI_OUTPUT", "stale")
	a := &Agent{outputDir: t.TempDir()}
	a.SetBashEnv(BashEnv{Inherit: "none", Allow: []string{"TEST_ALLOWED"}})

	got, err := a.bash(t.Context(), `test -z "${TEST_PRIVATE+x}" && printf '%s:%s' "$TEST_ALLOWED" "$TOKI_OUTPUT"`)
	if err != nil || got.String() != "exit 0\nok:"+a.outputDir {
		t.Fatal("wrong Bash environment", err)
	}
}

func TestBashProxyEnv(t *testing.T) {
	parent := []string{"http_proxy=http://proxy.invalid:3128", "HTTPS_PROXY=http://proxy.invalid:3128/", "all_proxy=socks5://127.0.0.1:8123", "no_proxy=localhost,127.0.0.1", "https_proxy=http://user:fixture@proxy.invalid:3128", "HTTP_PROXY=http://proxy.invalid?token=fixture", "OPENAI_API_KEY=fixture"}
	for _, tc := range []struct {
		policy BashEnv
		want   []string
	}{
		{BashEnv{}, parent[:6]},
		{BashEnv{Inherit: "none"}, parent[:6]},
		{BashEnv{Deny: []string{"*_proxy", "*_PROXY"}}, nil},
		{BashEnv{Inherit: "none", Deny: []string{"http_proxy", "all_proxy", "HTTPS_PROXY", "HTTP_PROXY"}}, parent[3:5]},
	} {
		want := append([]string{"LANG=C.UTF-8"}, tc.want...)
		if tc.policy.Inherit == "none" {
			want = tc.want
		}

		if got := tc.policy.build(parent, ""); !slices.Equal(got, want) {
			t.Fatal("wrong proxy inheritance")
		}
	}
}

func TestConfiguredBashProxy(t *testing.T) {
	parent := []string{"ALL_PROXY=old", "http_proxy=old", "HTTPS_PROXY=old", "no_proxy=localhost"}

	for _, mode := range []string{"all", "minimal", "none"} {
		e := BashEnv{HTTPProxy: "http://new", Inherit: mode, Deny: []string{"https_proxy"}}

		want := []string{"no_proxy=localhost", "HTTP_PROXY=http://new", "HTTPS_PROXY=http://new", "http_proxy=http://new"}
		if mode == "minimal" {
			want = append([]string{"LANG=C.UTF-8"}, want...)
		}

		if !slices.Equal(e.build(parent, ""), want) {
			t.Fatal(mode)
		}
	}
}
