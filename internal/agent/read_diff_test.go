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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readResult(text string) message {
	content := "exit 0\n" + text
	return message{Role: "tool", Command: "cat -- ./file", BashOK: true, Content: content, OriginalBytes: new(len(content))}
}

func TestReadDiffHunks(t *testing.T) {
	pad := strings.Repeat("sample line\n", 100)
	for _, tc := range []struct{ name, before, after, want string }{
		{"replace", pad + "old\n" + pad, pad + "new\n" + pad, "@@ -99,5 +99,5 @@\n sample line\n sample line\n-old\n+new\n sample line\n sample line\n"},
		{"insert", "first\n" + pad, "new\nfirst\n" + pad, "@@ -1,2 +1,3 @@\n+new\n first\n sample line\n"},
		{"delete", pad + "remove\n", pad, "@@ -99,3 +99,2 @@\n sample line\n sample line\n-remove\n"},
		{"newline", pad + "end", pad + "end\n", "-end\n\\ No newline at end of file\n+end\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			messages := []message{readResult(tc.before), readResult(tc.after)}
			messages[1].CallID = "second"

			got := requestHistory(messages)[1]
			if !got.fileDiff || !strings.HasSuffix(got.Content, tc.want) || got.CallID != "second" || messages[1].Content != "exit 0\n"+tc.after || messages[1].fileDiff {
				t.Fatal(got.Content)
			}
		})
	}
}

func TestReadDiffBypass(t *testing.T) {
	pad := strings.Repeat("large text\n", 150)
	before, after := readResult(pad+"old\n"), readResult(pad+"new\n")

	full := func(a, b message) {
		t.Helper()

		if got := requestHistory([]message{a, b})[1]; got.Content != b.Content || got.fileDiff {
			t.Fatalf("unexpected diff: %q, %q", a.Command, b.Command)
		}
	}
	for _, cmd := range []string{"cat file # raw", "cat foo bar", "cat ../foo", "cat /tmp/x", "cat *.txt", "cat $FILE", "cat file | sort", "cat -n file", "head file"} {
		a, b := before, after
		a.Command, b.Command = cmd, cmd
		full(a, b)
	}

	for _, mutate := range []func(*message){
		func(m *message) { m.BashOK = false },
		func(m *message) { m.Command = "cat other" },
		func(m *message) { m.OriginalBytes = nil },
		func(m *message) { m.OriginalBytes = new(len(m.Content) + 1) },
		func(m *message) { *m = readResult(pad + "\x00\n") },
	} {
		a, b := before, after
		mutate(&a)
		mutate(&b)
		full(a, after)
		full(before, b)
	}

	full(before, readResult("small\n"))
	full(before, readResult(strings.Repeat("new text\n", 200)))
}

func TestReadDiffBoundedChain(t *testing.T) {
	var msgs []message
	for i := range 6 {
		msgs = append(msgs, readResult(strings.Repeat("large text\n", 150)+fmt.Sprintln(i)))
	}

	got := requestHistory(msgs)
	for i, diff := range []bool{false, true, true, true, false, true} {
		if got[i].fileDiff != diff || got[i].Content != requestHistory(msgs[:i+1])[i].Content {
			t.Fatalf("unstable read %d", i)
		}
	}

	s := Session{Messages: msgs, sessionMeta: sessionMeta{Archived: []checkpointEntry{{Index: 0}}}}
	if projected := s.projection(); projected[1].Content != msgs[1].Content || !projected[2].fileDiff {
		t.Fatal("diff depends on archived base")
	}
}

func TestReadDiffAfterResume(t *testing.T) {
	dir := t.TempDir()
	a := persistedAgent(t, dir)
	path := filepath.Join(dir, "data")

	var lines strings.Builder
	for i := range 180 {
		fmt.Fprintf(&lines, "line %d %x\n", i, i*i)
	}

	first := lines.String()
	second := strings.Replace(first, "line 90 ", "edited 90 ", 1)
	step := 0

	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		step++
		msg := message{Role: "assistant"}

		if step <= 3 {
			data := first
			if step > 1 {
				data = second
			}

			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}

			msg.Calls = []call{invocationFor(fmt.Sprint(step), "bash", `{"command":"cat data"}`)}
		} else {
			msg.Content = "done"
		}

		return completion{message: msg}, nil
	})
	if _, err := a.Turn(t.Context(), "read"); err != nil {
		t.Fatal(err)
	}

	stats := a.ContextStats()
	if stats.FileDiffs != 1 || stats.Repeats != 1 || stats.DiffBytes <= 0 || stats.ProjectedBytes+stats.DiffBytes+stats.SavedBytes != stats.OriginalBytes {
		t.Fatal(stats)
	}

	before := a.context("")

	a.session.Close()

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	s, err := OpenSessionAt(dir, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	after := s.projection()

	i := len(after) - 4
	if !after[i].fileDiff || before[i].Content != after[i].Content || !strings.Contains(after[i].Content, "+edited 90 ") || s.Messages[i].Content != "exit 0\n"+second {
		t.Fatal("changed projection or lost full text after resume")
	}
}
