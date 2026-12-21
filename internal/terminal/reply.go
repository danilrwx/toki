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

	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"github.com/danilrwx/toki/internal/theme"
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

func LayoutReply(raw string, width int) (string, []Button) {
	return LayoutReplyWithBackground(raw, width, nil)
}

func LayoutReplyWithBackground(raw string, width int, background *theme.Palette) (string, []Button) {
	d := document{[]byte(raw), width}
	root := parser.Parse(text.NewReader(d.source))

	var (
		rows    []string
		buttons []Button
	)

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
			lang := codeLanguage(n, d.source)

			payload := string(n.Lines().Value(d.source))
			if strings.EqualFold(lang, "mermaid") {
				if diagram := renderMermaid(strings.TrimSuffix(payload, "\n"), width-5); diagram != "" {
					value = diagram
				}
			}

			block, button := codeBlock(lang, value, width, background)
			if button.End > 0 {
				button.Row += len(rows)
				button.Text = payload
				buttons = append(buttons, button)
			}

			rows = append(rows, block...)

		default:
			rows = append(rows, strings.Split(ansi.Hardwrap(value, width, true), "\n")...)
		}
	}

	return strings.Join(rows, "\n"), buttons
}

// codeBlock adds vertical padding only to shaded blocks.
func codeBlock(lang, code string, width int, background *theme.Palette) ([]string, Button) {
	bg := ""
	if background != nil {
		bg = ThemeBackground(*background)
	}

	inset := min(3, max(0, width-2))
	right := min(2, max(0, width-inset-4))
	inner := max(1, width-inset-right)

	prefix := ""
	if inset > 0 {
		prefix = "\x1b[90m▎\x1b[39m" + strings.Repeat(" ", inset-1)
	}

	var rows []string

	appendRow := func(line string) {
		row := prefix + line
		if bg != "" {
			row = bg + strings.ReplaceAll(row, "\x1b[0m", "\x1b[0m"+bg) + strings.Repeat(" ", max(0, width-ansi.StringWidth(row))) + "\x1b[49m"
		}

		rows = append(rows, row)
	}

	if bg != "" {
		appendRow("")
	}

	for _, line := range strings.Split(ansi.Hardwrap(code, inner, true), "\n") {
		appendRow(line)
	}

	if inner < 4 {
		if bg != "" {
			appendRow("")
		}

		return rows, Button{}
	}

	action := "⧉ Copy"
	if ansi.StringWidth(action) > inner {
		action = "Copy"
	}

	label := ""

	if lang != "" {
		const sep = "  ·  "

		room := inner - ansi.StringWidth(action+sep)
		if room >= ansi.StringWidth(lang) {
			label = lang + sep
		}
	}

	appendRow("")

	start := inset + ansi.StringWidth(label)
	button := Button{Row: len(rows), Start: start, End: start + ansi.StringWidth(action)}
	appendRow("\x1b[90m" + label + action + "\x1b[39m")

	if bg != "" {
		appendRow("")
	}

	return rows, button
}
