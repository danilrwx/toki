// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

const maxToolLayout = 16 << 10

func parseShell(source string) *syntax.File {
	file, err := syntax.NewParser(syntax.KeepComments(true)).Parse(strings.NewReader(source), "")
	if err != nil {
		return nil
	}

	return file
}

// shfmt preserves short, single-line blocks. Suggest breaks at structural
// boundaries only, never inside words, substitutions or here-document data.
func expandShell(source string, file *syntax.File) string {
	var positions []syntax.Pos

	protected := make(map[uint]bool)
	body := func(stmts []*syntax.Stmt, end syntax.Pos) {
		if len(stmts) > 0 {
			positions = append(positions, stmts[0].Pos(), end)
		}
	}

	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Word:
			return false
		case *syntax.Redirect:
			if n.Op == syntax.Hdoc || n.Op == syntax.DashHdoc {
				protected[n.OpPos.Line()] = true
			}

			return false
		case *syntax.BinaryCmd:
			positions = append(positions, n.Y.Pos())
		case *syntax.IfClause:
			end := n.FiPos
			if n.Else != nil {
				end = n.Else.Position
			}

			body(n.Then, end)
		case *syntax.ForClause:
			body(n.Do, n.DonePos)
		case *syntax.WhileClause:
			body(n.Do, n.DonePos)
		case *syntax.Block:
			body(n.Stmts, n.Rbrace)
		case *syntax.Subshell:
			body(n.Stmts, n.Rparen)
		case *syntax.CaseClause:
			for _, item := range n.Items {
				positions = append(positions, item.Pos())
			}

			positions = append(positions, n.Esac)
		}

		return true
	})
	slices.SortFunc(positions, func(a, b syntax.Pos) int { return int(a.Offset()) - int(b.Offset()) })

	var out strings.Builder

	last := 0

	for _, pos := range positions {
		i := int(pos.Offset())
		if !pos.IsValid() || protected[pos.Line()] || i <= last || i >= len(source) {
			continue
		}

		prev := strings.TrimRight(source[last:i], " \t")
		if prev == "" || strings.HasSuffix(prev, "\n") {
			continue
		}

		out.WriteString(source[last:i])
		out.WriteByte('\n')

		last = i
	}

	out.WriteString(source[last:])

	return out.String()
}

func printShell(file *syntax.File, indent uint, single bool) string {
	var out strings.Builder

	printer := syntax.NewPrinter(syntax.Indent(indent), syntax.SwitchCaseIndent(true), syntax.SingleLine(single))
	if printer.Print(&out, file) != nil {
		return ""
	}

	return strings.TrimSuffix(out.String(), "\n")
}

// This projection never feeds execution, the journal, or the tool inspector.
func layoutBash(source string, indent uint) string {
	if len(source) > maxToolLayout {
		return source
	}

	original := parseShell(source)
	if original == nil {
		return source
	}

	expanded := parseShell(expandShell(source, original))
	if expanded == nil {
		return source
	}

	text := printShell(expanded, indent, false)
	if text == "" || len(text) > maxToolLayout {
		return source
	}
	// Compare normalized prints as a guard against unexpected changes in parsing.
	check := parseShell(text)
	if check == nil || printShell(original, indent, true) != printShell(check, indent, true) {
		return source
	}

	return text
}
