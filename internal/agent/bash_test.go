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
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestBashSSHAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TOKI_TEST_PRIVATE", "not for bash")

	a := &Agent{bashEnv: BashEnv{Inherit: "minimal"}}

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
	parent := []string{"PATH=/bin", "HOME=/home", "LANG=fr", "SSH_AUTH_SOCK=/sock", "GOFLAGS=-mod=readonly", "GOPRIVATE=private", "TEST_TOKEN=fake", "EMPTY=", "TOKI_OUTPUT=/old", "TOKI_SKILLS=/old"}
	for _, tc := range []struct {
		policy BashEnv
		want   []string
	}{
		{BashEnv{}, parent[:8]},
		{BashEnv{Inherit: "all", ModelKeys: map[string]bool{"TEST_TOKEN": true}, Allow: []string{"TEST_*"}}, slices.Concat(parent[:6], parent[7:8])},
		{BashEnv{Inherit: "minimal"}, []string{"LANG=C.UTF-8", "PATH=/bin", "HOME=/home", "SSH_AUTH_SOCK=/sock"}},
		{BashEnv{Inherit: "none"}, []string{}},
		{BashEnv{Inherit: "none", SkillDir: "/skills"}, []string{"TOKI_SKILLS=/skills"}},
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
		{BashEnv{Inherit: "minimal"}, parent[:6]},
		{BashEnv{Inherit: "none"}, parent[:6]},
		{BashEnv{Inherit: "minimal", Deny: []string{"*_proxy", "*_PROXY"}}, nil},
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

func TestBashLongOutput(t *testing.T) {
	dir := t.TempDir()
	a := &Agent{outputDir: dir}

	got, err := a.bash(t.Context(), `printf START; head -c 50000 /dev/zero | tr '\0' x; printf END`)
	if err != nil || got.ExitCode != 0 || !got.Limited || !strings.HasPrefix(got.Text, "START") || !strings.HasSuffix(got.Text, "END") {
		t.Fatalf("unexpected result: %v, exit %d", err, got.ExitCode)
	}

	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("files: %v %v", files, err)
	}

	data, err := os.ReadFile(filepath.Join(dir, files[0].Name()))
	if err != nil || string(data) != "START"+strings.Repeat("x", 50000)+"END" {
		t.Fatalf("bad full output: %v %d", err, len(data))
	}

	info, err := files[0].Info()
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file permissions: %v %v", info, err)
	}
}

func TestBashOutputSaveFailure(t *testing.T) {
	a := &Agent{outputDir: filepath.Join(t.TempDir(), "missing")}

	got, err := a.bash(t.Context(), `head -c 50000 /dev/zero; printf END`)
	if err != nil || got.ExitCode != 0 || !strings.Contains(got.Text, "saving full output failed") || !strings.HasSuffix(got.Text, "END") {
		t.Fatalf("unexpected result: %v, exit %d", err, got.ExitCode)
	}
}

func TestBashOutputFileLimit(t *testing.T) {
	dir := t.TempDir()
	o := &limitedOutput{dir: dir}
	_, _ = o.Write([]byte(strings.Repeat("x", outputFileLimit+1)))
	text, limited := o.result()

	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(err)
	}

	info, err := files[0].Info()
	if err != nil || info.Size() != outputFileLimit || !limited || !strings.Contains(text, "truncated at 16 MiB") {
		t.Fatalf("bad limit: %v %v", info, err)
	}
}

func TestOutputSpillBoundary(t *testing.T) {
	dir := t.TempDir()
	o := limitedOutput{dir: dir}

	raw := strings.Repeat("0123456789abcdefg", 12000)
	for _, end := range []int{100, outputLimit, outputLimit + 1, 72003, 89112, len(raw)} {
		chunk := raw[o.total:end]
		if n, err := o.Write([]byte(chunk)); err != nil || n != len(chunk) {
			t.Fatal(n, err)
		}

		if end == outputLimit {
			if text, limited := o.result(); limited || text != raw[:end] || o.file != nil {
				t.Fatal("spilled at the exact limit")
			}
		}
	}

	text, limited := o.result()
	if !limited || !strings.HasPrefix(text, raw[:outputLimit/2]) || !strings.HasSuffix(text, raw[len(raw)-outputLimit/2:]) || !strings.Contains(text, "156000 bytes omitted") {
		t.Fatal("incorrect preview")
	}

	data, err := os.ReadFile(o.file.Name())
	if err != nil || string(data) != raw {
		t.Fatal("incomplete log", err)
	}
}

func TestPrivateAndFailedBashSpill(t *testing.T) {
	a := &Agent{outputDir: t.TempDir()}

	const command = `head -c 50000 /dev/zero; printf 'last error' >&2; exit 7`

	text, err := a.RunLocal(t.Context(), command, true)
	if err != nil || strings.Contains(text, "$TOKI_OUTPUT") || !strings.HasSuffix(text, "last error") {
		t.Fatal("private preview", err)
	}

	if entries, err := os.ReadDir(a.outputDir); err != nil || len(entries) != 0 {
		t.Fatal("saved private output", err)
	}

	out, err := a.bash(t.Context(), command)
	if err != nil || out.ExitCode != 7 || out.success() || !strings.Contains(out.Text, "$TOKI_OUTPUT/") || !strings.HasSuffix(out.Text, "last error") {
		t.Fatal("exit or stderr lost", err)
	}

	if len(out.Text)+out.filteredBytes != 50000+len("last error") {
		t.Fatal("wrong original size")
	}
}

func TestBashSpillCancellation(t *testing.T) {
	dir := t.TempDir()
	sh := systemShell{dir: dir, outputDir: dir}

	const command = `head -c 50000 /dev/zero; sleep 30`

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	done := make(chan error, 1)

	go func() { _, err := sh.Run(ctx, command, []string{"PATH=/usr/bin:/bin"}); done <- err }()

	for ctx.Err() == nil {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}

		if len(entries) == 1 {
			cancel()
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("canceled log retained", err)
	}
}

func TestSpillWriteErrorRemovesPartialLog(t *testing.T) {
	o := limitedOutput{dir: t.TempDir()}

	_, _ = o.Write(make([]byte, outputLimit+1))
	if o.file == nil {
		t.Fatal(o.fileErr)
	}

	if err := o.file.Close(); err != nil {
		t.Fatal(err)
	}

	if n, err := o.Write([]byte("end")); err != nil || n != 3 {
		t.Fatal("write error propagated to child", err)
	}

	text, limited := o.result()
	if !limited || !strings.Contains(text, "saving full output failed") || !strings.HasSuffix(text, "end") || strings.Contains(text, o.dir) {
		t.Fatal("wrong failure preview")
	}

	if _, err := os.Stat(o.file.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial log retained", err)
	}
}

func TestBashCallerDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	sh := systemShell{dir: t.TempDir()}
	if _, err := sh.Run(ctx, "sleep 30", []string{"PATH=/usr/bin:/bin"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestBashWaitDelayContinuesTurn(t *testing.T) {
	t.Parallel()

	a := persistedAgent(t, t.TempDir())
	requests := 0
	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		requests++
		if requests == 1 {
			// Only stdout stays open after Bash exits.
			tool := invocationFor("bg", "bash", `{"command":"sleep 4 2>/dev/null & printf started"}`)
			return completion{message: message{Role: "assistant", Calls: []call{tool}}}, nil
		}

		last := r.history[len(r.history)-1]
		if last.CallID != "bg" || last.BashOK || !strings.HasPrefix(last.Content, "exit 0") ||
			!strings.Contains(last.Content, "output may be incomplete") || !strings.HasSuffix(last.Content, "started") {
			t.Fatalf("unexpected Bash result: %q", last.Content)
		}

		return completion{message: message{Role: "assistant", Content: "finished"}}, nil
	})

	if answer, err := a.Turn(t.Context(), "task"); err != nil || answer != "finished" || requests != 2 {
		t.Fatal(answer, err, requests)
	}
}

func TestBashWaitDelayKeepsCapturedLog(t *testing.T) {
	t.Parallel()

	a := &Agent{outputDir: t.TempDir()}
	// Only stderr stays open. The saved log cannot promise the full output.
	const cmd = `head -c 50000 /dev/zero; printf END >&2; sleep 4 >/dev/null &`

	text, err := a.RunLocal(t.Context(), cmd, false)
	if err != nil || !strings.Contains(text, "output may be incomplete") || !strings.HasSuffix(text, "END") ||
		!strings.Contains(text, "$TOKI_OUTPUT/") || strings.Contains(text, "full output:") {
		t.Fatal("missing or mislabeled partial output", err)
	}

	files, err := os.ReadDir(a.outputDir)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}

	data, err := os.ReadFile(filepath.Join(a.outputDir, files[0].Name()))
	if err != nil || len(data) != 50003 || string(data[50000:]) != "END" {
		t.Fatal("lost captured output", err)
	}
}

func TestBashRedirectedBackgroundOutput(t *testing.T) {
	a := &Agent{}
	for _, code := range []string{"0", "7"} {
		text, err := a.RunLocal(t.Context(), `sleep 0.1 >/dev/null 2>&1 & printf done; exit `+code, true)
		if err != nil || text != "exit "+code+"\ndone" {
			t.Fatal(text, err)
		}
	}
}
