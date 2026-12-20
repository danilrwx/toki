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
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const doubleClickInterval = 350 * time.Millisecond

type lineClick struct {
	at           time.Time
	x, y, offset int
	text         string
}

// Freeze the visible frame so streaming updates cannot move text under a drag.
type selection struct {
	screen     string
	start, end tea.MouseMsg
	moved      bool
	button     *replyButton
	history    *selectionHistory
}

// A drag starting in the transcript can scroll its frozen history. Once the
// wheel moves, Y coordinates refer to transcript rows, not terminal rows.
type selectionHistory struct {
	content               string
	rows                  []string
	offset, height, width int
	footer                string
}

func (s *selection) scroll(m tea.MouseMsg, delta int) bool {
	h := s.history
	if h == nil {
		return false
	}

	if h.rows == nil {
		h.rows = strings.Split(h.content, "\n")
		screen := strings.SplitN(s.screen, "\n", h.height+1)

		h.footer = ""
		if len(screen) > h.height {
			h.footer = "\n" + screen[h.height]
		}

		s.start.Y += h.offset
	}

	h.offset = max(0, min(h.offset+delta, len(h.rows)-h.height))

	s.track(m)
	s.moved = true

	return true
}

func (s *selection) track(m tea.MouseMsg) {
	if h := s.history; h != nil && h.rows != nil {
		m.Y = h.offset + max(0, min(m.Y, h.height-1))
	}

	s.end = m
	if m.X != s.start.X || m.Y != s.start.Y {
		s.moved = true
	}
}

func (c *chat) selectText(m tea.MouseMsg) tea.Cmd {
	if m.Action == tea.MouseActionPress {
		c.drag = nil
		drag := &selection{screen: c.View(), start: m, end: m}

		height := c.visibleRows()
		if m.Y >= 0 && m.Y < height && c.content != "" {
			drag.history = &selectionHistory{content: c.content, offset: c.view.YOffset, height: height, width: c.view.Width}
		}

		if m.Button == tea.MouseButtonLeft && m.Y >= 0 && m.Y < height && c.confirmModel == nil {
			if button, ok := c.buttons[c.view.YOffset+m.Y]; ok && m.X >= 2+button.start && m.X < 2+button.end {
				drag.button = &button
			}
		}

		if m.Button != tea.MouseButtonLeft || drag.button != nil || drag.history == nil {
			c.lineClick = lineClick{}
		}

		c.drag = drag

		return nil
	}

	if c.drag == nil || m.Button != c.drag.start.Button && (m.Action != tea.MouseActionRelease || m.Button != tea.MouseButtonNone) {
		return nil
	}

	c.drag.track(m)

	if m.Action == tea.MouseActionRelease && !c.drag.moved && c.drag.button != nil {
		b := c.drag.button

		c.drag = nil
		if c.confirmModel != nil {
			return nil
		}

		return c.copyClipboard(b.text, true)
	}

	if m.Action == tea.MouseActionRelease && c.drag.start.Button == tea.MouseButtonLeft && !c.drag.moved && c.modelMenu() && (c.cancel == nil || c.operation == answering) && c.drag.start.X == m.X && c.drag.start.Y == m.Y && c.drag.end.X == m.X && c.drag.end.Y == m.Y {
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

	if m.Action != tea.MouseActionRelease {
		return nil
	}

	drag := c.drag

	c.drag = nil
	if !drag.moved && drag.start.Button == tea.MouseButtonLeft && drag.history != nil && c.confirmModel == nil {
		return c.copyLineOnDoubleClick(drag, time.Now())
	}

	c.lineClick = lineClick{}
	text := drag.text()
	quote := drag.start.Button == tea.MouseButtonRight

	if strings.TrimSpace(text) == "" {
		return nil
	}

	if quote {
		if c.confirmModel == nil && c.picker == "" {
			c.quoteDraft(text)
		}

		return nil
	}

	return c.copyClipboard(text, false)
}

func (c *chat) copyLineOnDoubleClick(drag *selection, now time.Time) tea.Cmd {
	x, y := drag.start.X, drag.start.Y
	previous := c.lineClick
	c.lineClick = lineClick{}

	rows := strings.SplitN(drag.screen, "\n", y+2)
	if y < 0 || y >= len(rows) {
		return nil
	}

	text := strings.TrimSpace(ansi.Strip(rows[y]))
	if text == "" {
		return nil
	}

	current := lineClick{at: now, x: x, y: y, offset: drag.history.offset, text: text}
	// Leave a little room for small pointer movements between clicks.
	if now.Sub(previous.at) <= doubleClickInterval && previous.y == y && previous.offset == current.offset && previous.text == text && x >= previous.x-2 && x <= previous.x+2 {
		return c.copyClipboard(text, true)
	}

	c.lineClick = current

	return nil
}

func (s *selection) bounds() (tea.MouseMsg, tea.MouseMsg) {
	a, b := s.start, s.end
	if a.Y > b.Y || a.Y == b.Y && a.X > b.X {
		return b, a
	}

	return a, b
}

func selectedColumns(row string, y int, a, b tea.MouseMsg) (int, int) {
	left, right := 0, ansi.StringWidth(row)
	if y == a.Y {
		left = max(0, a.X)
	}

	if y == b.Y {
		right = min(right, b.X+1)
	}

	return left, right
}

func (s *selection) text() string {
	a, b := s.bounds()
	if a.Y == b.Y && a.X == b.X {
		return ""
	}

	var rows []string
	if h := s.history; h != nil && h.rows != nil {
		rows = h.rows
	} else {
		rows = strings.Split(s.screen, "\n")
	}

	var parts []string

	for i := max(0, a.Y); i <= b.Y && i < len(rows); i++ {
		row := rows[i]
		if h := s.history; h != nil && h.rows != nil {
			row = ansi.Truncate(row, h.width, "")
		}

		left, right := selectedColumns(row, i, a, b)

		part := ""
		if left < right {
			part = ansi.Cut(ansi.Strip(row), left, right)
		}

		parts = append(parts, strings.TrimRight(part, " "))
	}

	return strings.Join(parts, "\n")
}

func (s *selection) highlight() string {
	a, b := s.bounds()

	empty := a.Y == b.Y && a.X == b.X
	if empty && (s.history == nil || s.history.rows == nil) {
		return s.screen
	}

	offset := 0
	footer := ""

	var rows []string
	if h := s.history; h != nil && h.rows != nil {
		offset = h.offset

		footer = h.footer
		for _, row := range h.rows[offset:min(offset+h.height, len(h.rows))] {
			row = ansi.Truncate(row, h.width, "")
			rows = append(rows, row+strings.Repeat(" ", max(0, h.width-ansi.StringWidth(row))))
		}
	} else {
		rows = strings.Split(s.screen, "\n")
	}

	for i := max(0, a.Y-offset); !empty && i <= b.Y-offset && i < len(rows); i++ {
		row := rows[i]

		left, right := selectedColumns(row, i+offset, a, b)
		if left < right {
			part := ansi.Cut(ansi.Strip(row), left, right)
			rows[i] = ansi.Truncate(row, left, "") + "\x1b[7m" + part + "\x1b[0m" + ansi.TruncateLeft(row, right, "")
		}
	}

	return strings.Join(rows, "\n") + footer
}

func (c *chat) mouse(m tea.MouseMsg) tea.Cmd {
	// Legacy X10 releases do not identify a button. Only accept one if
	// Toki already owns an active selection.
	legacyRelease := c.drag != nil && m.Action == tea.MouseActionRelease && m.Button == tea.MouseButtonNone
	if c.view.MouseWheelEnabled && (m.Button == tea.MouseButtonLeft || m.Button == tea.MouseButtonRight || legacyRelease) {
		return c.selectText(m)
	}

	var cmd tea.Cmd

	if c.view.MouseWheelEnabled && m.Action == tea.MouseActionPress && (m.Button == tea.MouseButtonWheelUp || m.Button == tea.MouseButtonWheelDown) {
		c.lineClick = lineClick{}
		if c.drag != nil {
			delta := c.view.MouseWheelDelta
			if m.Button == tea.MouseButtonWheelUp {
				delta = -delta
			}

			if c.drag.scroll(m, delta) {
				c.view.SetYOffset(c.drag.history.offset)
				return nil
			}

			c.drag = nil
		}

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
