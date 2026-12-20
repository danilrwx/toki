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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkToolPayload measures text sent as tool results, not JSON or tokens.
// A fixed-width placeholder replaces the random name of each recovery file.
func BenchmarkToolPayload(b *testing.B) {
	var tests, dense, mixed, matches, timed strings.Builder

	for i := range 500 {
		if i%2 == 0 {
			fmt.Fprintf(&mixed, "?\texample.org/project/pkg%03d\t[no test files]\n", i)
		} else {
			fmt.Fprintf(&mixed, "ok\texample.org/project/pkg%03d\t(cached)\n", i)
		}

		fmt.Fprintf(&matches, "service%d/config.go:23:const Timeout = 45\n", i)
		fmt.Fprintf(&timed, "2026-01-01T10:00:00.%03dZ INFO waiting for worker\n", i)
		fmt.Fprintf(&tests, "ok\texample.org/project/pkg%03d\t0.012s\n", i)
		fmt.Fprintf(&dense, "%03d: %08x\n", i, uint32(i)*2654435761)
	}

	log := strings.Repeat("waiting for worker\n", 500) + "worker ready\n"
	for _, tc := range []struct {
		name, command, text string
		repeat              bool
	}{
		{"MixedGoTests", "go test ./...", mixed.String(), false},
		{"Search", "rg -n Timeout", matches.String(), false},
		{"TimedLog", "cat worker.log", timed.String() + "ERROR timeout\n", false},
		{"GoTests", "go test ./...", tests.String(), false},
		{"RepeatedLog", "cat worker.log", log, false},
		{"UniqueRows", "cat data", dense.String(), false},
		{"ChangedRead", "cat data", dense.String(), true},
		{"ReadTwice", "cat data", dense.String(), true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			a := Agent{outputDir: b.TempDir()}

			text := a.preview(tc.command, tc.text)
			if text != tc.text {
				files, err := os.ReadDir(a.outputDir)
				if err != nil || len(files) != 1 {
					b.Fatal("missing recovery file")
				}

				name := files[0].Name()

				original, err := os.ReadFile(filepath.Join(a.outputDir, name))
				if err != nil || string(original) != tc.text || !strings.Contains(text, name) {
					b.Fatal("not reversible")
				}

				text = strings.Replace(text, name, "1234567890.log", 1)
			}

			m := message{Role: "tool", BashOK: true, Command: tc.command, Content: "exit 0\n" + text}

			input := []message{m}
			if tc.repeat {
				m.OriginalBytes = new(len(m.Content))

				input[0] = m
				if tc.name == "ChangedRead" {
					m.Content = strings.Replace(m.Content, "250: ", "250: changed ", 1)
					m.OriginalBytes = new(len(m.Content))
				}

				input = append(input, m)
			}

			raw := len(input) * (len("exit 0\n") + len(tc.text))

			if tc.name == "ChangedRead" {
				raw += len("changed ")

				patch := requestHistory(input)[1].Content
				if !strings.Contains(patch, "+250: changed ") {
					b.Fatal("missing changed line")
				}
			}

			var sent int
			for b.Loop() {
				sent = 0
				for _, msg := range requestHistory(input) {
					sent += len(msg.Content)
				}
			}

			b.ReportMetric(float64(raw), "raw-B")
			b.ReportMetric(float64(sent), "sent-B")
		})
	}
}
