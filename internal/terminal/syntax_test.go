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
	"github.com/muesli/termenv"
)

func TestCodeFenceDisplayAndCopy(t *testing.T) {
	const payload = "\treturn \"界界界界界界\", 42 // comment\n"

	for _, lang := range []string{"go", "not-a-real-lexer", ""} {
		t.Run(lang, func(t *testing.T) {
			const width = 17

			raw := "```" + lang + "\n" + payload + "```"
			view, buttons := LayoutReply(raw, width, "")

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

func TestCodeBackground(t *testing.T) {
	for _, tc := range []struct {
		bg   termenv.Color
		want string
	}{
		{termenv.RGBColor("#1d2021"), "\x1b[48;2;40;43;44m"},
		{termenv.RGBColor("#ffffff"), "\x1b[48;2;242;242;242m"},
		{termenv.ANSIColor(0), ""},
		{termenv.NoColor{}, ""},
	} {
		if got := CodeBackground(tc.bg); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.bg, got, tc.want)
		}
	}
}

func TestShadedCodeRows(t *testing.T) {
	const (
		payload = "1234567890界\n\nx\n"
		width   = 12
	)

	bg := CodeBackground(termenv.RGBColor("#1d2021"))
	view, buttons := LayoutReply("```\n"+payload+"```\n\nAfter", width, bg)

	if len(buttons) != 1 || buttons[0].Text != payload {
		t.Fatal("copy payload changed")
	}

	rows := strings.Split(view, "\n")
	if len(rows) != 8 || strings.Contains(rows[0]+strings.Join(rows[5:], ""), bg) {
		t.Fatalf("unexpected block boundaries: %q", rows)
	}

	for _, row := range rows[1:5] {
		if !strings.HasPrefix(row, bg) || !strings.HasSuffix(row, "\x1b[49m") || ansi.StringWidth(row) != width {
			t.Errorf("unexpected code row: %q", row)
		}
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
