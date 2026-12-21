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
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Coordinates are in the wrapped transcript, before the two-column indent.
// Payloads come from the Markdown AST, never from matching rendered labels.
type Button struct {
	Row, Start, End int
	Text            string
}

func codeLanguage(n ast.Node, source []byte) string {
	if block, ok := n.(*ast.FencedCodeBlock); ok {
		return ExpandTabs(strings.Map(Clean, string(block.Language(source))))
	}

	return ""
}

// A terminal expands tabs relative to its cursor, while ANSI width and wrap
// helpers don't. Normalize only the display, never the clipboard payload.
func ExpandTabs(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

// CodeBackground uses only a reported RGB value. An ANSI palette index
// can be remapped by the terminal and may also be a detection fallback.
func CodeBackground(background termenv.Color) string {
	rgb, ok := background.(termenv.RGBColor)
	if !ok {
		return ""
	}

	color := termenv.ConvertToRGB(rgb)
	_, _, lightness := color.Hsl()
	target := 1.0

	if lightness >= 0.5 {
		target = 0
	}

	// Move each channel 5% toward white on dark backgrounds or black on light ones.
	color.R += (target - color.R) * 0.05
	color.G += (target - color.G) * 0.05
	color.B += (target - color.B) * 0.05
	r, g, b := color.RGB255()

	return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r, g, b)
}

func LayoutReply(raw string, width int, codeBG string) (string, []Button) {
	d := document{[]byte(raw), width}
	root := parser.Parse(text.NewReader(d.source))

	var (
		rows    []string
		buttons []Button
	)

	button := func(title, payload string, lead string) {
		if width < ansi.StringWidth(title) {
			return
		}

		start := width - ansi.StringWidth(title)
		line := ansi.Truncate(lead, max(0, start-1), "")

		line += strings.Repeat("─", max(0, start-ansi.StringWidth(line)-1))
		if start > 0 {
			line += " "
		}

		buttons = append(buttons, Button{Row: len(rows), Start: start, End: width, Text: payload})
		rows = append(rows, Dim.Render(line)+Accent.Render(title))
	}

	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		value := ExpandTabs(d.render(n))
		if value == "" {
			continue
		}

		if len(rows) > 0 {
			rows = append(rows, "")
		}

		switch n.(type) {
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			lead := "─"
			if lang := codeLanguage(n, d.source); lang != "" {
				lead += " " + lang + " "
			}

			button("[ Copy ]", string(n.Lines().Value(d.source)), lead)

			codeWidth := width
			gutter := ""

			if width >= 12 {
				codeWidth -= 2
				gutter = "  "
			}

			for _, line := range strings.Split(ansi.Hardwrap(value, codeWidth, true), "\n") {
				line = gutter + line
				if codeBG != "" {
					// Syntax highlighting resets the background between tokens.
					padding := strings.Repeat(" ", max(0, width-ansi.StringWidth(line)))
					line = codeBG + strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+codeBG) + padding + "\x1b[49m"
				}

				rows = append(rows, line)
			}

			rows = append(rows, Dim.Render(strings.Repeat("─", width)))
		default:
			rows = append(rows, strings.Split(ansi.Hardwrap(value, width, true), "\n")...)
		}
	}

	return strings.Join(rows, "\n"), buttons
}
