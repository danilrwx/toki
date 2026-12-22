// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func (c *chat) diagKey(k tea.KeyMsg) {
	if k.Paste {
		return
	}

	switch k.String() {
	case "esc", "q", "ctrl+c", "f12":
		c.diagOpen = false
	case "up":
		c.diagOffset++
	case "down":
		c.diagOffset--
	case "pgup":
		c.diagOffset += max(1, c.height-8)
	case "pgdown":
		c.diagOffset -= max(1, c.height-8)
	case "home":
		c.diagOffset = 1 << 29
	case "end":
		c.diagOffset = 0
	}

	c.diagOffset = max(0, c.diagOffset)
}

func (c *chat) diagView() string {
	inner, rows := panelSize(c.width, c.height)
	all := c.diagLines()
	visual := make([]string, 0, len(all))

	for _, line := range all {
		visual = append(visual, splitVisual(line, inner)...)
	}

	offset := min(c.diagOffset, max(0, len(visual)-1))
	last := len(visual) - offset
	first := max(0, last-rows)
	lines := visual[first:last]

	if len(lines) == 0 {
		lines = []string{"No diagnostic events yet."}
	}

	title := fmt.Sprintf("Diagnostics · JSONL · %d events", len(all))
	hint := "Esc close · F12 · ↑↓ scroll · PgUp PgDn"

	return panelScreen(title, lines, hint, c.width, c.height)
}

func (c *chat) diagLines() []string {
	if c.diag == nil {
		return nil
	}

	return c.diag.Lines(0)
}

func splitVisual(line string, width int) []string {
	if width < 1 {
		return []string{line}
	}

	return splitLines(ansi.Hardwrap(line, width, true))
}

func splitLines(text string) []string {
	if text == "" {
		return []string{""}
	}

	var lines []string

	start := 0

	for i := range len(text) {
		if text[i] == '\n' {
			lines = append(lines, text[start:i])
			start = i + 1
		}
	}

	return append(lines, text[start:])
}
