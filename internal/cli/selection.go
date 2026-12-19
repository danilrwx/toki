package cli

import (
	"io"
	"strings"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Freeze the visible frame so streaming updates cannot move text under a drag.
type selection struct {
	screen     string
	start, end tea.MouseMsg
}

func (c *chat) selectText(m tea.MouseMsg) tea.Cmd {
	if m.Action == tea.MouseActionPress {
		c.drag = nil
		c.drag = &selection{c.View(), m, m}

		return nil
	}

	if c.drag == nil {
		return nil
	}

	c.drag.end = m
	if m.Action != tea.MouseActionRelease {
		return nil
	}

	_, text := c.drag.render()
	c.drag = nil

	if strings.TrimSpace(text) == "" {
		return nil
	}

	out := c.terminal

	return func() tea.Msg {
		if err := clipboard.WriteAll(text); err != nil {
			if out == nil {
				return pasteError{err}
			}
			// SSH and headless sessions may have clipboard tools but no display.
			if _, err := io.WriteString(out, ansi.SetSystemClipboard(text)); err != nil {
				return pasteError{err}
			}
		}

		return nil
	}
}

func (s *selection) render() (string, string) {
	a, b := s.start, s.end
	if a.Y == b.Y && a.X == b.X {
		return s.screen, ""
	}

	if a.Y > b.Y || (a.Y == b.Y && a.X > b.X) {
		a, b = b, a
	}

	rows := strings.Split(s.screen, "\n")

	var parts []string

	for i := max(0, a.Y); i <= b.Y && i < len(rows); i++ {
		row := rows[i]

		left, right := 0, ansi.StringWidth(row)
		if i == a.Y {
			left = max(0, a.X)
		}

		if i == b.Y {
			right = min(right, b.X+1)
		}

		part := ""
		if left < right {
			part = ansi.Cut(ansi.Strip(row), left, right)
			rows[i] = ansi.Truncate(row, left, "") + "\x1b[7m" + part + "\x1b[0m" + ansi.TruncateLeft(row, right, "")
		}

		parts = append(parts, strings.TrimRight(part, " "))
	}

	return strings.Join(rows, "\n"), strings.Join(parts, "\n")
}
