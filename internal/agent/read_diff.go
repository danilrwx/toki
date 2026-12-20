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
	"unicode/utf8"
)

// Only diff complete captures, never a folded preview or an older result
// whose original size is unknown. The journal remains the source of both reads.
func capturedRead(m message) string {
	if !m.BashOK || m.OriginalBytes == nil || *m.OriginalBytes != len(m.Content) {
		return ""
	}

	text, ok := strings.CutPrefix(m.Content, "exit 0\n")
	if !ok || !utf8.ValidString(text) || strings.ContainsAny(text, "\x00\r\x1b\uFFFD") {
		return ""
	}

	return text
}

// One bounded, linear-time hunk. Include two lines on either side so an
// insertion or deletion is unambiguous. Distant changes may be cheaper in full.
func readDiff(base, current message) string {
	if catPath(current.Command) == "" {
		return ""
	}

	before, after := capturedRead(base), capturedRead(current)
	if before == "" || after == "" {
		return ""
	}

	old := strings.SplitAfter(before, "\n")
	next := strings.SplitAfter(after, "\n")

	if old[len(old)-1] == "" {
		old = old[:len(old)-1]
	}

	if next[len(next)-1] == "" {
		next = next[:len(next)-1]
	}

	prefix := 0
	for prefix < min(len(old), len(next)) && old[prefix] == next[prefix] {
		prefix++
	}

	endOld, endNew := len(old), len(next)
	for endOld > prefix && endNew > prefix && old[endOld-1] == next[endNew-1] {
		endOld--
		endNew--
	}

	start := max(0, prefix-2)
	tail := min(2, len(next)-endNew)

	var b strings.Builder
	b.WriteString("exit 0\n[Diff from previous visible result of this same cat command. Append ` # raw` for full output.]\n")
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", start+1, endOld+tail-start, start+1, endNew+tail-start)

	write := func(sign byte, lines []string) {
		for _, line := range lines {
			b.WriteByte(sign)
			b.WriteString(line)

			if !strings.HasSuffix(line, "\n") {
				b.WriteString("\n\\ No newline at end of file\n")
			}
		}
	}
	write(' ', next[start:prefix])
	write('-', old[prefix:endOld])
	write('+', next[prefix:endNew])
	write(' ', next[endNew:endNew+tail])

	if b.Len() > len(current.Content)/2 {
		return ""
	}

	return b.String()
}
