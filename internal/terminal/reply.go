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
	"unicode"
	"unicode/utf8"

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

// WrapText replaces a separator with a visual line break. Track byte offsets
// separately from cell widths so styles, links and graphemes stay intact.
// breaks records the original separator before each prose row for selection.
func WrapText(s string, width int, row int, breaks map[int]string) string {
	breaks[row] = "\n"

	if width < 1 {
		return s
	}

	var (
		out          strings.Builder
		state        byte
		start, cells int
		after, used  int
	)

	space := -1

	for i := 0; i < len(s); {
		pos := i
		seq, w, n, next := ansi.DecodeSequence(s[i:], state, nil)
		state = next
		i += n

		if seq == "\n" {
			row++
			breaks[row] = "\n"
			cells, space = 0, -1
		}

		if w == 0 {
			continue
		}

		r, _ := utf8.DecodeRuneInString(seq)
		if cells > 0 && unicode.IsSpace(r) && r != '\u00a0' && r != '\u202f' {
			space, after, used = pos, i, cells+w
		}

		cells += w
		if cells <= width || cells == w {
			continue
		}

		if space < 0 {
			// A single oversized word must split between graphemes.
			space, after, used = pos, pos, cells-w
		}

		out.WriteString(s[start:space])

		if after < len(s) && s[after] != '\n' {
			out.WriteByte('\n')

			row++
			breaks[row] = strings.Clone(s[space:after])
		}

		start, cells, space = after, cells-used, -1
	}

	if out.Len() == 0 {
		return s
	}

	out.WriteString(s[start:])

	return out.String()
}

func LayoutReply(raw string, width int) (string, []Button) {
	return LayoutReplyWithBackground(raw, width, nil)
}

func LayoutReplyWithBackground(raw string, width int, background *theme.Palette) (string, []Button) {
	value, buttons, _ := LayoutStyledReply(raw, width, background, background != nil, theme.Appearance{})

	return value, buttons
}

func LayoutStyledReply(raw string, width int, palette *theme.Palette, shade bool, a theme.Appearance) (string, []Button, map[int]string) {
	d := document{source: []byte(raw), width: width, links: !a.DisableHyperlinks && !a.Monochrome, plainLinks: a.PlainLinks, showLinkURL: a.ShowLinkURL}
	root := parser.Parse(text.NewReader(d.source))
	breaks := make(map[int]string)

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
				if diagram := renderMermaid(strings.TrimSuffix(payload, "\n"), width-3); diagram != "" {
					value = diagram
				}
			}

			if a.PlainCode {
				value = ansi.Strip(value)
			}

			block, button := styledCode(lang, value, width, palette, shade, a)
			if button.End > 0 {
				button.Row += len(rows)
				button.Text = payload
				buttons = append(buttons, button)
			}

			rows = append(rows, block...)

		default:
			rows = append(rows, strings.Split(closeWrappedLinks(WrapText(value, width, len(rows), breaks)), "\n")...)
		}
	}

	return strings.Join(rows, "\n"), buttons, breaks
}

func codeBlock(lang, code string, width int, p *theme.Palette) ([]string, Button) {
	return styledCode(lang, code, width, p, p != nil, theme.Appearance{})
}

func styledCode(lang, code string, width int, p *theme.Palette, shade bool, a theme.Appearance) ([]string, Button) {
	s := NewSurface(a.Code, width, p, shade, "▎")

	x := 1
	if a.Code.X != nil {
		x = *a.Code.X
	}

	mark := strings.TrimSpace(s.Marker)
	inset := min(max(0, width-2), ansi.StringWidth(mark)+x)
	right := min(x, max(0, width-inset-4))
	inner := max(1, width-inset-right)

	var rows []string
	if s.Top {
		rows = append(rows, s.Rule())
	}

	appendRow := func(line string, i int) {
		prefix := strings.Repeat(" ", inset)
		if mark != "" && ansi.StringWidth(mark) <= inset && (i == 0 || mark == "▎" || mark == "┃") {
			prefix = "\x1b[90m" + mark + "\x1b[39m" + strings.Repeat(" ", inset-ansi.StringWidth(mark))
		}

		rows = append(rows, s.Style(prefix+line, i))
	}
	for range s.Pad {
		appendRow("", -1)
	}

	for i, line := range strings.Split(ansi.Hardwrap(code, inner, true), "\n") {
		appendRow(line, i)
	}

	action := ""
	if !a.HideCopy && inner >= 4 {
		action = "⧉ Copy"
		if a.Emoji {
			action = "📋 Copy"
		}

		if ansi.StringWidth(action) > inner {
			action = "Copy"
		}
	}

	label := ""

	if !a.HideLanguage && lang != "" {
		sep := ""
		if action != "" {
			sep = "  ·  "
		}

		if ansi.StringWidth(lang+sep+action) <= inner {
			label = lang + sep
		}
	}

	var button Button

	if label != "" || action != "" {
		appendRow("", -1)

		if action != "" {
			start := inset + ansi.StringWidth(label)
			button = Button{Row: len(rows), Start: start, End: start + ansi.StringWidth(action)}
		}

		appendRow("\x1b[90m"+label+"\x1b[39m"+action, -1)
	}

	for range s.Pad {
		appendRow("", -1)
	}

	if s.Bottom {
		rows = append(rows, s.Rule())
	}

	return rows, button
}

// Make each wrapped row independently renderable when the viewport clips it.
func closeWrappedLinks(s string) string {
	const start = "\x1b]8;;"

	const end = "\x1b\\"

	var out strings.Builder

	active := ""

	for len(s) > 0 {
		if strings.HasPrefix(s, start) {
			n := strings.Index(s[len(start):], end)
			if n >= 0 {
				seq := s[:len(start)+n+len(end)]
				if n == 0 {
					active = ""
				} else {
					active = seq
				}

				out.WriteString(seq)
				s = s[len(seq):]

				continue
			}
		}

		if s[0] == '\n' && active != "" {
			out.WriteString(start + end + "\n" + active)
		} else {
			out.WriteByte(s[0])
		}

		s = s[1:]
	}

	if active != "" {
		out.WriteString(start + end)
	}

	return out.String()
}
