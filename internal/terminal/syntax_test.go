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

	"github.com/danilrwx/toki/internal/theme"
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
			for _, row := range rows[:len(rows)-2] {
				code.WriteString(strings.TrimPrefix(row, "▎ "))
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

func TestOnlyShadedCodeHasVerticalPadding(t *testing.T) {
	const payload = "hello\n\nworld\n"

	palette := theme.Palette{1: "#0a141e"}
	raw := "```go\n" + payload + "```"
	view, buttons := LayoutReplyWithBackground(raw, 20, &palette)
	plain, plainButtons := LayoutReply(raw, 20)

	want := Button{Row: 5, Start: 9, End: 15, Text: payload}
	plainWant := want

	plainWant.Row--
	if len(buttons) != 1 || buttons[0] != want || len(plainButtons) != 1 || plainButtons[0] != plainWant {
		t.Fatal(buttons, plainButtons)
	}

	rows := strings.Split(view, "\n")

	unshaded := strings.Split(plain, "\n")
	if len(rows) != 7 || len(unshaded) != 5 || ansi.Strip(rows[5]) != "▎ go  ·  ⧉ Copy     " || ansi.Strip(rows[1]) != "▎ hello             " {
		t.Fatal(ansi.Strip(view))
	}

	for _, i := range []int{0, 6} {
		if strings.TrimSpace(ansi.Strip(rows[i])) != "▎" {
			t.Fatal("missing code padding")
		}
	}

	for i, line := range unshaded {
		if strings.TrimRight(ansi.Strip(rows[i+1]), " ") != strings.TrimRight(ansi.Strip(line), " ") {
			t.Fatal("unexpected layout change", i)
		}
	}

	for i, row := range rows {
		if !strings.HasPrefix(row, "\x1b[48;2;10;20;30m") || !strings.HasSuffix(row, "\x1b[49m") || ansi.StringWidth(row) != 20 || !strings.HasPrefix(ansi.Strip(row), "▎") {
			t.Errorf("row %d: %q", i, row)
		}
	}
}

func TestShadedCodeNarrowWidths(t *testing.T) {
	for width := 8; width <= 24; width++ {
		rows, button := codeBlock("long-language-name", "界界界界界界界界界界", width, &theme.Palette{})
		if button.Row != len(rows)-2 || !strings.HasSuffix(ansi.Cut(ansi.Strip(rows[button.Row]), button.Start, button.End), "Copy") {
			t.Fatal(width, "missing Copy")
		}

		for _, row := range rows {
			if ansi.StringWidth(row) != width {
				t.Fatal(width, ansi.Strip(row))
			}
		}
	}
}

func TestReplyWordWrap(t *testing.T) {
	for _, tt := range []struct {
		raw   string
		width int
		want  string
	}{
		{"Это **русский** текст", 9, "Это\nрусский\nтекст"},
		{"a two-word test", 8, "a\ntwo-word\ntest"},
		{"one 界界界\nabc def", 5, "one\n界界\n界\nabc\ndef"},
		{"one abcdefghij", 4, "one\nabcd\nefgh\nij"},
	} {
		view, _ := LayoutReply(tt.raw, tt.width)
		if got := ansi.Strip(view); got != tt.want {
			t.Errorf("%q: got %q, want %q", tt.raw, got, tt.want)
		}
	}
}

func TestWrapTextKeepsStylesAndExplicitBreaks(t *testing.T) {
	const word = "\x1b[32mдрузья\x1b[0m"

	const text = "Привет " + word + "\n123456 \n\n  да"

	if got := WrapText(text, 6, 0, make(map[int]string)); got != "Привет\n"+word+"\n123456\n\n  да" {
		t.Fatalf("wrapped text: %q", got)
	}
}
