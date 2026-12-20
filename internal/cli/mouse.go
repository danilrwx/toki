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
	"io"
	"strings"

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

	if m.Action == tea.MouseActionRelease && c.modelMenu() && c.cancel == nil && c.drag.start.X == m.X && c.drag.start.Y == m.Y && c.drag.end.X == m.X && c.drag.end.Y == m.Y {
		row := m.Y

		if height := c.visibleRows(); height > 0 {
			row -= height + 1
		}

		if n := c.visible(); row >= 0 && row < n {
			c.drag = nil
			c.selected = c.menuStart(n) + row
			cmd := c.key(tea.KeyMsg{Type: tea.KeyEnter})

			return cmd
		}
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

	write := c.copyText
	if write == nil {
		ctx := c.ctx
		write = func(text string) error { return writeClipboard(ctx, text) }
	}

	return func() tea.Msg {
		if err := write(text); err != nil {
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

func (c *chat) mouse(m tea.MouseMsg) tea.Cmd {
	// Legacy X10 releases do not identify a button. Only accept one if
	// Toki already owns a selection started with the left button.
	legacyRelease := c.drag != nil && m.Action == tea.MouseActionRelease && m.Button == tea.MouseButtonNone
	if c.view.MouseWheelEnabled && (m.Button == tea.MouseButtonLeft || legacyRelease) {
		return c.selectText(m)
	}

	var cmd tea.Cmd

	c.drag = nil
	if c.view.MouseWheelEnabled && m.Action == tea.MouseActionPress && (m.Button == tea.MouseButtonWheelUp || m.Button == tea.MouseButtonWheelDown) {
		if len(c.menu) > 0 {
			step := 1
			if m.Button == tea.MouseButtonWheelUp {
				step = -1
			}

			c.selected = max(0, min(len(c.menu)-1, c.selected+step))
		} else {
			c.view, cmd = c.view.Update(m)
		}
	}

	return cmd
}
