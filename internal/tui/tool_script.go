// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"cmp"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/terminal"
	"github.com/danilrwx/toki/internal/theme"
	"mvdan.cc/sh/v3/syntax"
)

// Cache source formatting separately from width-dependent wrapping.
type shellView struct {
	text                     string
	changed, original, plain bool
	indent                   int
}

func (v *shellView) render(call string, width int, noColor bool, a theme.Appearance) (string, bool) {
	plain := noColor || a.Monochrome || a.PlainTools

	indent := cmp.Or(a.ToolIndent, 2)
	if v.indent != indent || v.original != a.OriginalTools || v.plain != plain {
		raw := strings.TrimPrefix(call, "$ ")

		text := raw
		if !a.OriginalTools {
			text = layoutBash(raw, uint(indent))
		}

		*v = shellView{text: text, changed: text != raw, indent: indent, original: a.OriginalTools, plain: plain}
		if !plain {
			v.text = highlightBash(text)
		}
	}

	text := v.text
	if strings.HasPrefix(call, "$ ") {
		text = "$ " + text
	}

	prefix := "  "
	if a.ToolMarker != "" && a.ToolMarker != "none" && width >= 8 {
		prefix = terminal.Marker.Render(a.ToolMarker) + " "
	}

	limit := max(1, min(width-ansi.StringWidth(prefix), cmp.Or(a.ToolWidth, 100)))
	text = ansi.Hardwrap(terminal.ExpandTabs(text), limit, true)

	return prefix + strings.ReplaceAll(text, "\n", "\n"+prefix), v.changed
}

// Here-document bodies are data. Restart the Bash lexer after each closing
// delimiter so quotes and backticks in the body cannot affect later commands.
func highlightBash(text string) string {
	if !strings.Contains(text, "<<") || len(text) > maxToolLayout {
		return terminal.HighlightCode("bash", text)
	}

	file := parseShell(text)
	if file == nil {
		return text
	}

	var out strings.Builder

	last := 0

	syntax.Walk(file, func(node syntax.Node) bool {
		r, ok := node.(*syntax.Redirect)
		if !ok || r.Hdoc == nil {
			return true
		}

		start, end := int(r.Hdoc.Pos().Offset()), int(r.Hdoc.End().Offset())
		if start < last || end < start || end > len(text) {
			return false
		}

		out.WriteString(terminal.HighlightCode("bash", text[last:start]))
		// Render each line separately so shorter lines are not padded.
		for i, line := range strings.Split(text[start:end], "\n") {
			if i > 0 {
				out.WriteByte('\n')
			}

			out.WriteString(ink(green, line))
		}

		last = end

		return false
	})
	out.WriteString(terminal.HighlightCode("bash", text[last:]))

	return out.String()
}
