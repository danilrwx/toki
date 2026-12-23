// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/terminal"
)

func panelTop(title string, width int) string {
	title = ansi.Truncate(title, width-5, "…")
	return terminal.Dim.Render("╭─ ") + terminal.Accent.Render(title) + terminal.Dim.Render(" "+strings.Repeat("─", width-5-ansi.StringWidth(title))+"╮")
}

func panelRow(text string, width int) string {
	text = ansi.Truncate(text, width-4, "…")
	return terminal.Dim.Render("│ ") + text + strings.Repeat(" ", width-4-ansi.StringWidth(text)) + terminal.Dim.Render(" │")
}

func panelBottom(width int) string {
	return terminal.Dim.Render("╰" + strings.Repeat("─", width-2) + "╯")
}

// Keep the right column visible when a title or command is long.
func columns(left, right string, width int) string {
	if right == "" {
		return left
	}

	space := width - ansi.StringWidth(right)
	if space < 4 {
		return ansi.Truncate(left, width, "…")
	}

	left = ansi.Truncate(left, space-2, "…")

	return left + strings.Repeat(" ", space-ansi.StringWidth(left)) + right
}

func menuHint(hint string, width int) string {
	parts := strings.Split(strings.TrimSpace(hint), " · ")
	for i, part := range parts {
		key, label, _ := strings.Cut(part, " ")
		switch key {
		case "Enter":
			key = "↵"
		case "↑↓", "←→", "↓", "Space", "Backspace", "Del", "Tab", "Esc", "F3", "R", "P", "C", "O":
		default:
			if !strings.HasPrefix(key, "Ctrl+") && !strings.HasPrefix(key, "Shift+") {
				parts[i] = terminal.Dim.Render(part)
				continue
			}
		}

		parts[i] = terminal.Marker.Render(key)
		if label != "" {
			parts[i] += " " + terminal.Dim.Render(label)
		}
	}

	return ansi.Truncate(strings.Join(parts, "   "), width, "…")
}

const selectionWidth = 2

func selectionPrefix(selected bool) string {
	if selected {
		return terminal.Marker.Render("❯ ")
	}

	return "  "
}

func panelSelection(text string, selected bool) string {
	if selected {
		text = terminal.Accent.Render(text)
	}

	return selectionPrefix(selected) + text
}

// The title replaces the top border on compact screens. Keep hints outside
// the frame so shortcuts aren't lost when the body scrolls.
func panelSize(width, height int) (int, int) {
	if width >= 48 && height >= 7 {
		return width - 4, height - 3
	}

	return width, height - 2
}

func panelScreen(title string, body []string, hint string, width, height int) string {
	inner, n := panelSize(width, height)
	rows := make([]string, height)

	rows[0] = terminal.Accent.Render(ansi.Truncate(title, width, "…"))
	if inner != width {
		rows[0] = panelTop("Toki · "+title, width)
		rows[height-2] = panelBottom(width)
	}

	for i := range n {
		var row string
		if i < len(body) {
			row = body[i]
		}

		if inner != width {
			row = panelRow(row, width)
		} else {
			row = ansi.Truncate(row, width, "…")
		}

		rows[i+1] = row
	}

	rows[height-1] = menuHint(hint, width)

	return strings.Join(rows, "\n")
}
