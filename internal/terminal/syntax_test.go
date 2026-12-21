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

package terminal

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestCodeFenceDisplayAndCopy(t *testing.T) {
	const payload = "\treturn \"界界界界界界\", 42 // comment\n"

	for _, lang := range []string{"go", "not-a-real-lexer", ""} {
		t.Run(lang, func(t *testing.T) {
			const width = 17

			raw := "```" + lang + "\n" + payload + "```"
			view, buttons := LayoutReply(raw, width)

			if len(buttons) != 1 || buttons[0].Text != payload {
				t.Fatalf("copy payload changed: %+v", buttons)
			}

			rows := strings.Split(ansi.Strip(view), "\n")
			for _, row := range rows {
				if ansi.StringWidth(row) > width {
					t.Fatalf("wide row: %q", row)
				}
			}

			var code strings.Builder
			for _, row := range rows[1 : len(rows)-1] {
				code.WriteString(strings.TrimPrefix(row, "  "))
			}

			if want := strings.TrimSuffix(ExpandTabs(payload), "\n"); code.String() != want {
				t.Fatalf("wrapped code = %q, want %q", code.String(), want)
			}
		})
	}
}

func TestHighlightCodeStripsControls(t *testing.T) {
	const code = "return \"\x1b[2J\u009b0m\""

	for _, lang := range []string{"go", "", "unknown-lang"} {
		if got := ansi.Strip(highlightCode(lang, code)); got != `return "[2J0m"` {
			t.Fatalf("%q: %q", lang, got)
		}
	}
}

func TestCodeBackgroundIncludesHeaderAndPreservesCopy(t *testing.T) {
	const (
		bg      = "\x1b[48;2;1;2;3m"
		payload = "hello\n\nworld\n"
	)

	view, buttons := LayoutReplyWithBackground("```go\n"+payload+"```", 20, bg)
	rows := strings.Split(view, "\n")

	if len(buttons) != 1 || buttons[0].Text != payload || buttons[0].Row != 0 {
		t.Fatalf("buttons: %+v", buttons)
	}

	for i := 0; i < len(rows)-1; i++ {
		if !strings.HasPrefix(rows[i], bg) || !strings.HasSuffix(rows[i], "\x1b[49m") || ansi.StringWidth(rows[i]) != 20 {
			t.Errorf("row %d: %q", i, rows[i])
		}
	}

	if strings.Contains(rows[len(rows)-1], bg) {
		t.Fatal("background leaked to border")
	}
}
