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
	"fmt"
	"strings"
	"testing"
)

func TestTests(t *testing.T) {
	goLog := strings.Repeat("ok\texample.org/project/pkg\t(cached)\n", 25)
	if got := compact("go test ./...", goLog); got != "[go test: 25 packages passed]\n" {
		t.Fatal(got)
	}

	var b strings.Builder
	b.WriteString("TAP version 13\n")

	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "# Subtest: case\nok %d - case\n  ---\n  duration_ms: 0.1\n  type: 'test'\n  ...\n", i)
	}

	b.WriteString("1..20\n# tests 20\n# suites 0\n# pass 20\n# fail 0\n# cancelled 0\n# skipped 0\n# todo 0\n# duration_ms 21.3\n")

	tap := b.String()
	for _, cmd := range []string{"node --test", "npm test"} {
		if got := compact(cmd, tap); !strings.Contains(got, "20 passed") {
			t.Fatal(got)
		}

		for _, bad := range []string{tap + "warning\n", strings.Replace(tap, "# fail 0", "# fail 1", 1), strings.Replace(tap, "ok 1 - case", "ok 1 - case\n# diagnostic", 1), tap[:len(tap)-40]} {
			if compact(cmd, bad) != bad {
				t.Fatal("hid unexpected test output")
			}
		}
	}

	for _, cmd := range []string{"go test ./... # raw", "git diff", "cat file"} {
		if compact(cmd, tap) != tap {
			t.Fatal(cmd)
		}
	}

	if s := goLog + "warning\n"; compact("go test ./...", s) != s {
		t.Fatal("lost warning")
	}
}

func TestStatus(t *testing.T) {
	var b strings.Builder
	for i := range 90 {
		fmt.Fprintf(&b, "?? file-%d.go\n", i)
	}

	const tail = " M tracked\n?? has spaces\n"
	b.WriteString(tail)

	got := compact("git status --short", b.String())
	if !strings.HasPrefix(got, "?? (90 untracked): ") || !strings.HasSuffix(got, tail) {
		t.Fatal(got)
	}

	for i := range 90 {
		if !strings.Contains(got, fmt.Sprintf("file-%d.go", i)) {
			t.Fatal(i)
		}
	}
}

func TestProgress(t *testing.T) {
	var b strings.Builder

	for i := 0; i <= 100; i++ {
		if i == 51 {
			b.WriteString("warning: slow\n")
		}

		fmt.Fprintf(&b, "\x1b[34mBuilding %d%%\x1b[0m\r", i)
	}

	got := compact("make", b.String())
	if !strings.Contains(got, "warning: slow\n[progress omitted] Building 100%") || strings.Contains(got, "\x1b") {
		t.Fatal(got)
	}
}
