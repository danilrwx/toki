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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewRecovery(t *testing.T) {
	a := New(Model{}, nil, "")
	a.outputDir = t.TempDir()

	const cmd = `printf 'ok repeated line\n%.0s' {1..500}; echo 'ERROR: 514'; printf 'ok repeated line\n%.0s' {1..500}`

	got, err := a.bash(t.Context(), cmd)
	if err != nil || strings.Count(got.String(), "[498 identical lines omitted]") != 2 || !strings.Contains(got.String(), "ERROR: 514") {
		t.Fatal(err, got)
	}

	files, err := os.ReadDir(a.outputDir)
	if err != nil || len(files) != 1 {
		t.Fatal(err, files)
	}

	name := files[0].Name()
	path := filepath.Join(a.outputDir, name)

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(err, info)
	}

	if !strings.Contains(got.String(), "$TOKI_OUTPUT/"+name) {
		t.Fatal(got)
	}

	result, err := a.bash(t.Context(), `cat "$TOKI_OUTPUT/`+name+`" # raw`)

	run := strings.Repeat("ok repeated line\n", 500)
	if err != nil || len(got.String())+got.filteredBytes != len(result.String()) || result.String() != "exit 0\n"+run+"ERROR: 514\n"+run {
		t.Fatal("recovery failed", err)
	}
}

func TestPreviewBypass(t *testing.T) {
	a := New(Model{}, nil, "")
	a.outputDir = t.TempDir()

	for _, suffix := range []string{" # raw", "; exit 1"} {
		got, err := a.bash(t.Context(), `printf 'repeated\n%.0s' {1..500}`+suffix)
		if err != nil || strings.Count(got.String(), "repeated\n") != 500 {
			t.Fatal(err, got)
		}
	}

	for _, text := range []string{"foo\nfoo\n", strings.Repeat("A\nB\n", 500), strings.Repeat("abc\x00\n", 500)} {
		if a.preview("cat log", text) != text {
			t.Fatal("unexpected filtering")
		}
	}

	a.outputDir = filepath.Join(t.TempDir(), "missing")

	text := strings.Repeat("repeated\n", 500)
	if a.preview("cat log", text) != text {
		t.Fatal("lost output on save failure")
	}
}

func TestMCPPreviewKeepsBothEnds(t *testing.T) {
	a := New(Model{}, nil, "")
	a.outputDir = t.TempDir()

	text := "HEAD:" + strings.Repeat("я", 50000) + ":TAIL"

	got := a.mcpPreview(text)
	if !strings.HasPrefix(got, "HEAD:") || !strings.Contains(got, ":TAIL\n[Original: \"$TOKI_OUTPUT/") {
		t.Fatalf("%d %d %q %q", len(got), len(text), got[:10], got[len(got)-10:])
	}

	files, err := os.ReadDir(a.outputDir)
	if err != nil || len(files) != 1 {
		t.Fatal(err, files)
	}

	data, err := os.ReadFile(filepath.Join(a.outputDir, files[0].Name()))
	if err != nil || string(data) != text {
		t.Fatal("saved MCP result changed", err)
	}
}
