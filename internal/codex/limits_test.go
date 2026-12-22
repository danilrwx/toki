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

package codex

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCodexLegacyAndError(t *testing.T) {
	var in strings.Builder

	q, err := readLimits(strings.NewReader("{\"id\":1}\n"+`{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":14,"windowDurationMins":10080}}}}`), &in)
	if err != nil || q.Weekly.Remaining != 86 || !q.FiveHour.Seen.IsZero() {
		t.Fatal(err, q)
	}

	_, err = readLimits(strings.NewReader(`{"id":1,"error":{"message":"private-fixture"}}`), &in)
	if err == nil || strings.Contains(err.Error(), "private-fixture") {
		t.Fatal("unsafe failure")
	}
}

func TestReadLimitsProtocolAndErrors(t *testing.T) {
	var sent strings.Builder

	// id 0 and malformed lines are ignored; the unknown limit ID falls back to rateLimits.
	q, err := readLimits(strings.NewReader(
		"not json\n"+
			`{"id":0,"result":{}}`+"\n"+
			`{"id":1,"result":{}}`+"\n"+
			`{"id":2,"result":{"rateLimitsByLimitID":{"other":{"primary":{"usedPercent":1}}},"rateLimits":{"primary":{"usedPercent":25,"windowDurationMins":300,"resetsAt":1700000000},"secondary":{"usedPercent":60,"windowDurationMins":10080}}}}`+"\n"), &sent)
	if err != nil || q.FiveHour.Remaining != 75 || q.Weekly.Remaining != 40 || q.FiveHour.Seen.IsZero() || q.FiveHour.Reset.IsZero() {
		t.Fatal(err, q)
	}

	if !strings.Contains(sent.String(), `"method":"account/rateLimits/read"`) {
		t.Fatal("query was not sent after initialize acknowledgement")
	}

	// Missing usedPercent contributes nothing and still completes.
	q, err = readLimits(strings.NewReader(`{"id":1}`+"\n"+`{"id":2,"result":{"rateLimits":{"primary":{}}}}`+"\n"), &sent)
	if err != nil || !q.FiveHour.Seen.IsZero() || !q.Weekly.Seen.IsZero() {
		t.Fatal(err, q)
	}

	// A null error is not treated as an error.
	q, err = readLimits(strings.NewReader(`{"id":1}`+"\n"+`{"id":2,"error":null,"result":{"rateLimitsByLimitID":{"codex":{"primary":{"usedPercent":10,"windowDurationMins":300}}}}}`+"\n"), &sent)
	if err != nil || q.FiveHour.Remaining != 90 {
		t.Fatal(err, q)
	}

	if _, err = readLimits(strings.NewReader(`{"id":1}`+"\n"+`{"id":2,"error":{"message":"SECRET"}}`+"\n"), &sent); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatal("error response leaked or accepted", err)
	}

	if _, err = readLimits(strings.NewReader(""), &sent); err == nil {
		t.Fatal("empty stream accepted")
	}

	if _, err = readLimits(strings.NewReader(`{"id":1}`+"\n"), errorWriter{}); err == nil {
		t.Fatal("write failure during query ignored")
	}
}

type errorWriter struct{}

func (errorWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestReadLimitsInitWriteFailure(t *testing.T) {
	if _, err := readLimits(strings.NewReader(""), errorWriter{}); err == nil {
		t.Fatal("init write failure ignored")
	}
}

func TestLimitsProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a shell script fixture")
	}

	dir := t.TempDir()

	script := `#!/bin/sh
IFS= read -r line || exit 1
printf '%s\n' '{"id":1,"result":{}}'
IFS= read -r line || exit 1
IFS= read -r line || exit 1
case "$line" in
  *account/rateLimits/read*) ;;
  *) exit 3 ;;
esac
printf '%s\n' '{"id":2,"result":{"rateLimitsByLimitID":{"codex":{"primary":{"usedPercent":30,"windowDurationMins":300},"secondary":{"usedPercent":80,"windowDurationMins":10080}}}}}'
`
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	oldPath := os.Getenv("PATH")

	t.Setenv("PATH", dir)

	q, err := Limits(t.Context(), t.TempDir(), "")
	if err != nil || q.FiveHour.Remaining != 70 || q.Weekly.Remaining != 20 {
		t.Fatal(err, q)
	}

	// An explicit proxy is inherited by the child and does not break parsing.
	t.Setenv("HTTP_PROXY", "http://wrong.invalid:1")
	t.Setenv("NO_PROXY", "")

	q, err = Limits(t.Context(), t.TempDir(), "http://127.0.0.1:2080")
	if err != nil || q.FiveHour.Remaining != 70 {
		t.Fatal("proxy changed query", err, q)
	}

	// Missing binary produces a bounded error without command output.
	t.Setenv("PATH", t.TempDir())

	if _, err := Limits(t.Context(), t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), "cannot start codex app-server") {
		t.Fatal("missing codex accepted", err)
	}

	// Empty home resolves the user home itself.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", dir)

	if _, err := Limits(t.Context(), "", ""); err != nil {
		t.Fatal("default home failed:", err)
	}

	_ = oldPath
}
