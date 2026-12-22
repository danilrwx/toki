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
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var parser = goldmark.New(goldmark.WithExtensions(extension.Table, extension.TaskList, extension.Strikethrough)).Parser()

type document struct {
	source      []byte
	width       int
	links       bool
	plainLinks  bool
	showLinkURL bool
}

// Only the screen sees styled text. Never execute HTML, fetch images or
// turn a model-supplied link into terminal control sequences in plain Markdown.
func Markdown(raw string, width int) string {
	d := document{source: []byte(strings.Map(Clean, raw)), width: max(1, width)}
	root := parser.Parse(text.NewReader(d.source))

	return d.children(root, "\n\n")
}

func (d document) children(n ast.Node, sep string) string {
	var b strings.Builder

	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		value := d.render(child)
		if value == "" {
			continue
		}

		if b.Len() > 0 {
			b.WriteString(sep)
		}

		b.WriteString(value)
	}

	return b.String()
}

func (d document) render(n ast.Node) string {
	switch v := n.(type) {
	case *ast.Text:
		data := v.Value(d.source)
		if !v.IsRaw() {
			data = util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(data)))
		}

		s := strings.Map(Clean, string(data))
		if v.SoftLineBreak() || v.HardLineBreak() {
			s += "\n"
		}

		return s
	case *ast.String:
		return string(v.Value)
	case *ast.Heading:
		return Accent.Render(d.children(v, ""))
	case *ast.Emphasis:
		if v.Level == 2 {
			return Accent.Render(d.children(v, ""))
		}

		return lipgloss.NewStyle().Italic(true).Render(d.children(v, ""))
	case *ext.Strikethrough:
		return lipgloss.NewStyle().Strikethrough(true).Render(d.children(v, ""))
	case *ast.CodeSpan:
		var code strings.Builder

		for part := v.FirstChild(); part != nil; part = part.NextSibling() {
			if t, ok := part.(*ast.Text); ok {
				code.Write(t.Value(d.source))
			}
		}

		return Marker.Render(strings.ReplaceAll(code.String(), "\n", " "))
	case *ast.Link:
		return d.link(v, v.Destination)
	case *ast.Image:
		return d.link(v, v.Destination)
	case *ast.AutoLink:
		label := d.linkStyle(string(v.Label(d.source)))
		return d.hyperlink(label, string(v.URL(d.source)))
	case *ast.RawHTML:
		return string(v.Segments.Value(d.source))
	case *ast.HTMLBlock:
		s := string(v.Lines().Value(d.source))
		if v.HasClosure() {
			s += string(v.ClosureLine.Value(d.source))
		}

		return strings.TrimSuffix(s, "\n")
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		code := strings.TrimSuffix(string(n.Lines().Value(d.source)), "\n")
		return highlightCode(codeLanguage(n, d.source), code)
	case *ast.ThematicBreak:
		return Dim.Render(strings.Repeat("─", min(40, d.width)))
	case *ast.Blockquote:
		return "│ " + strings.ReplaceAll(d.children(v, "\n\n"), "\n", "\n│ ")
	case *ast.List:
		var items []string

		for item := v.FirstChild(); item != nil; item = item.NextSibling() {
			prefix := "• "
			if v.IsOrdered() {
				prefix = strconv.Itoa(v.Start+len(items)) + ". "
			}

			body := d.children(item, "\n")
			items = append(items, Marker.Render(prefix)+strings.ReplaceAll(body, "\n", "\n"+strings.Repeat(" ", ansi.StringWidth(prefix))))
		}

		return strings.Join(items, "\n")
	case *ext.TaskCheckBox:
		if v.IsChecked {
			return "[x] "
		}

		return "[ ] "
	case *ext.Table:
		return d.table(v)
	default:
		return d.children(n, "")
	}
}

func (d document) link(n ast.Node, url []byte) string {
	label := d.children(n, "")

	dest := strings.Map(Clean, string(url))
	if label == dest || label == "" {
		return d.hyperlink(d.linkStyle(dest), dest)
	}

	styled := d.linkStyle(label)

	linked := d.hyperlink(styled, dest)
	if linked != styled && !d.showLinkURL {
		return linked
	}

	return linked + Dim.Render(" ("+dest+")")
}

func (d document) linkStyle(label string) string {
	if d.plainLinks {
		return label
	}

	return Link.Render(label)
}

// Only absolute web URLs can become terminal controls. Never put untrusted
// control characters in an OSC payload, even if the URL parser accepts them.
func (d document) hyperlink(label, dest string) string {
	dest = string(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations([]byte(dest)))))
	if !d.links || strings.IndexFunc(dest, unicode.IsControl) >= 0 {
		return label
	}

	u, err := url.Parse(dest)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return label
	}

	return "\x1b]8;;" + dest + "\x1b\\" + label + "\x1b]8;;\x1b\\"
}

func (d document) table(t *ext.Table) string {
	widths := make([]int, len(t.Alignments))

	var rows [][]string

	for r := t.FirstChild(); r != nil; r = r.NextSibling() {
		var row []string

		for cell := r.FirstChild(); cell != nil; cell = cell.NextSibling() {
			value := d.children(cell, "")
			widths[len(row)] = max(widths[len(row)], ansi.StringWidth(value))
			row = append(row, value)
		}

		rows = append(rows, row)
	}

	size := 3 * (len(widths) - 1)
	for _, w := range widths {
		size += w
	}

	var lines []string

	for i, row := range rows {
		if size > d.width && len(rows) > 1 {
			if i > 0 {
				for j, value := range row {
					lines = append(lines, Accent.Render(rows[0][j])+": "+value)
				}

				lines = append(lines, "")
			}

			continue
		}

		for j, value := range row {
			row[j] += strings.Repeat(" ", widths[j]-ansi.StringWidth(value))
		}

		line := strings.Join(row, " │ ")
		if i == 0 {
			line = Accent.Render(line)
		}

		lines = append(lines, line)
	}

	return strings.TrimSuffix(strings.Join(lines, "\n"), "\n")
}

// Summarize recognizable command text, not claimed filesystem changes.
func BashSummary(calls []string) string {
	var labels []string

	for _, line := range calls {
		cmd, err := strconv.Unquote(strings.TrimPrefix(line, "$ "))
		if err != nil {
			continue
		}

		if strings.ContainsAny(cmd, "\n;|&$`<>\\\"'()") {
			continue
		}

		words := strings.Fields(cmd)
		if len(words) < 2 {
			continue
		}

		label := ""

		switch words[0] {
		case "cat", "head", "tail", "less", "wc", "gofmt", "sed", "rg", "grep":
			file := words[len(words)-1]
			if strings.HasPrefix(file, "-") || file == "." {
				continue
			}

			if (words[0] == "rg" || words[0] == "grep" || words[0] == "sed") && len(words) < 3 {
				continue
			}

			label = words[0] + " " + file
		case "git", "go", "npm", "cargo", "make":
			if !strings.HasPrefix(words[1], "-") {
				label = words[0] + " " + words[1]
			}
		}

		if label != "" && !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}

	if len(labels) == 0 {
		return ""
	}

	return " · " + strings.Join(labels, " · ")
}
