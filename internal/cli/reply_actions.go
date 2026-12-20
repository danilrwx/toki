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

package cli

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Coordinates are in the wrapped transcript, before the two-column indent.
// Payloads come from the Markdown AST, never from matching rendered labels.
type replyButton struct {
	row, start, end int
	text            string
}

func codeLanguage(n ast.Node, source []byte) string {
	if block, ok := n.(*ast.FencedCodeBlock); ok {
		return expandDisplayTabs(strings.Map(clean, string(block.Language(source))))
	}

	return ""
}

// A terminal expands tabs relative to its cursor, while ANSI width and wrap
// helpers don't. Normalize only the display, never the clipboard payload.
func expandDisplayTabs(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

func layoutReply(raw string, width int) (string, []replyButton) {
	d := document{[]byte(raw), width}
	root := parser.Parse(text.NewReader(d.source))

	var (
		rows    []string
		buttons []replyButton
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

		buttons = append(buttons, replyButton{row: len(rows), start: start, end: width, text: payload})
		rows = append(rows, dim.Render(line)+accent.Render(title))
	}

	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		value := expandDisplayTabs(d.render(n))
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
				rows = append(rows, gutter+line)
			}

			rows = append(rows, dim.Render(strings.Repeat("─", width)))
		default:
			rows = append(rows, strings.Split(ansi.Hardwrap(value, width, true), "\n")...)
		}
	}

	return strings.Join(rows, "\n"), buttons
}

func (c *chat) quoteDraft(text string) {
	var quote strings.Builder
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		quote.WriteString("> " + line + "\n")
	}

	draft := c.editor.Value()
	if draft != "" {
		draft += "\n\n"
	}

	c.setInput(draft + c.foldPaste(quote.String()) + "\n")
}
