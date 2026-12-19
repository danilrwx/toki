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

		if err != nil || got != "exit 0\n"+want {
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
	if err != nil || got != "exit 0\nok:"+a.outputDir {
		t.Fatal("wrong Bash environment", err)
	}
}
