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

package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/terminal"
)

const (
	doubleClickInterval = 350 * time.Millisecond
	lineFlashDuration   = 200 * time.Millisecond
)

func (c *chat) applyMouse() {
	c.view.MouseWheelEnabled = c.cfg.UI.Mouse == nil || *c.cfg.UI.Mouse
	c.view.MouseWheelDelta = c.cfg.UI.ScrollLines
}

type lineClick struct {
	at           time.Time
	x, y, offset int
	text         string
	button       tea.MouseButton
}

type lineFlash struct {
	row  int
	text string
}
type lineFlashDone struct{ flash *lineFlash }

// Freeze the visible frame so streaming updates cannot move text under a drag.
type selection struct {
	screen     string
	start, end tea.MouseMsg
	moved      bool
	button     *terminal.Button
	history    *selectionHistory
	auto       *selectionScroll
}

// A drag starting in the transcript can scroll its frozen history. Once the
// history scrolls, Y coordinates refer to transcript rows, not terminal rows.
type selectionHistory struct {
	content               string
	prose                 map[int]proseRow
	rows                  []string
	offset, height, width int
	maxOffset             int
	footer                string
}

// One timer per continuous stay at an edge. A queued tick cannot restart a
// drag after release, wheel input, or movement back inside the transcript.
type selectionScroll struct{ cursor tea.MouseMsg }

func (t *selectionScroll) tick(delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg { return t })
}

func (h *selectionHistory) edgeStep(y int) int {
	switch {
	case y <= 0 && h.offset > 0:
		return -1
	case y > 0 && y >= h.height-1 && h.offset < h.maxOffset:
		return min(4, y-h.height+2)
	default:
		return 0
	}
}

func (s *selection) followEdge(m tea.MouseMsg) tea.Cmd {
	if !s.moved || s.history == nil || s.history.edgeStep(m.Y) == 0 {
		s.auto = nil
		return nil
	}

	if s.auto != nil {
		s.auto.cursor = m
		return nil
	}

	s.auto = &selectionScroll{cursor: m}

	return s.auto.tick(120 * time.Millisecond)
}

func (c *chat) scrollSelection(t *selectionScroll) tea.Cmd {
	s := c.drag
	if s == nil || s.auto != t {
		return nil
	}

	h := s.history
	step := h.edgeStep(t.cursor.Y)
	c.moveSelection(t.cursor, step)

	if h.edgeStep(t.cursor.Y) == 0 {
		s.auto = nil
		return nil
	}

	return t.tick(60 * time.Millisecond)
}

func (c *chat) moveSelection(m tea.MouseMsg, delta int) {
	s := c.drag
	h := s.history

	if h.rows == nil {
		h.rows = strings.Split(h.content, "\n")
		screen := strings.SplitN(s.screen, "\n", h.height+1)

		h.footer = ""
		if len(screen) > h.height {
			h.footer = "\n" + screen[h.height]
		}

		s.start.Y += h.offset
	}

	h.offset = max(0, min(h.offset+delta, h.maxOffset))

	s.track(m)
	s.moved = true

	if c.taskPanel != nil {
		c.taskPanel.offset = h.maxOffset - h.offset
	} else {
		c.view.SetYOffset(h.offset)
	}
}

func (s *selection) track(m tea.MouseMsg) {
	if h := s.history; h != nil {
		if m.Action == tea.MouseActionMotion && (m.Y < 0 || m.Y >= h.height) {
			s.moved = true
		}

		m.Y = max(0, min(m.Y, h.height-1))
		if h.rows != nil {
			m.Y += h.offset
		}
	}

	s.end = m
	if m.X != s.start.X || m.Y != s.start.Y {
		s.moved = true
	}
}

func (c *chat) selectText(m tea.MouseMsg) tea.Cmd {
	return c.selectHistoryText(m, &c.transcript, false)
}

func (c *chat) selectHistoryText(m tea.MouseMsg, history *transcript, readOnly bool) tea.Cmd {
	if m.Action == tea.MouseActionPress {
		c.flash = nil
		c.drag = nil
		drag := &selection{screen: c.View(), start: m, end: m}

		height := history.visibleRows()
		if m.Y >= 0 && m.Y < height && history.content != "" {
			drag.history = &selectionHistory{content: history.content, prose: history.prose, offset: history.view.YOffset, height: height, width: history.view.Width, maxOffset: history.view.TotalLineCount() - history.padding - height}
		}

		if m.Button == tea.MouseButtonLeft && m.Y >= 0 && m.Y < height {
			if button, ok := history.buttons[history.view.YOffset+m.Y]; ok && m.X >= button.Start && m.X < button.End {
				drag.button = &button
			}
		}

		if drag.button != nil || drag.history == nil || c.lineClick.button != m.Button {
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

		return c.copyClipboard(b.Text, true)
	}

	if !readOnly && m.Action == tea.MouseActionRelease && c.drag.start.Button == tea.MouseButtonLeft && !c.drag.moved && c.modelMenu() && (c.cancel == nil || c.operation == answering) && c.drag.start.X == m.X && c.drag.start.Y == m.Y && c.drag.end.X == m.X && c.drag.end.Y == m.Y {
		row := m.Y - c.inputAreaTop()

		n := c.visible()
		if c.modelPanel() {
			row = m.Y - 2
			n = c.choiceCount(c.screenSize, 3)
		}

		if c.selectRow(n, row) {
			c.drag = nil
			cmd := c.key(tea.KeyMsg{Type: tea.KeyEnter})

			return cmd
		}
	}

	if m.Action != tea.MouseActionRelease {
		return c.drag.followEdge(m)
	}

	drag := c.drag

	c.drag = nil
	if !drag.moved && drag.history != nil && (drag.start.Button == tea.MouseButtonLeft || c.picker == "") {
		return c.doubleClickLine(drag, time.Now())
	}

	c.lineClick = lineClick{}
	text := drag.text()
	quote := drag.start.Button == tea.MouseButtonRight

	if strings.TrimSpace(text) == "" {
		return nil
	}

	if quote {
		if !readOnly && c.picker == "" {
			c.quoteDraft(text)
		}

		return nil
	}

	return c.copyClipboard(text, false)
}

func (c *chat) doubleClickLine(drag *selection, now time.Time) tea.Cmd {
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

	current := lineClick{at: now, x: x, y: y, offset: drag.history.offset, text: text, button: drag.start.Button}
	// Leave a little room for small pointer movements between clicks.
	if previous.button == current.button && now.Sub(previous.at) <= doubleClickInterval && previous.y == y && previous.offset == current.offset && previous.text == text && x >= previous.x-2 && x <= previous.x+2 {
		flash := &lineFlash{row: current.offset + y, text: text}
		c.flash = flash
		done := tea.Tick(lineFlashDuration, func(time.Time) tea.Msg { return lineFlashDone{flash: flash} })

		if current.button == tea.MouseButtonRight {
			c.quoteDraft(text)
			return done
		}

		return tea.Batch(c.copyClipboard(text, true), done)
	}

	c.lineClick = current

	return nil
}

func (c *chat) flashLine(screen string) string {
	if c.flash == nil || c.drag != nil {
		return screen
	}

	history := &c.transcript
	if p := c.taskPanel; p != nil && p.agents && p.detail {
		history = c.agentTaskHistory(p)
	}

	y := c.flash.row - history.view.YOffset
	if y < 0 || y >= history.visibleRows() {
		return screen
	}

	rows := strings.Split(screen, "\n")
	if y >= len(rows) {
		return screen
	}

	plain := ansi.Strip(rows[y])
	if strings.TrimSpace(plain) != c.flash.text {
		return screen
	}

	line := strings.TrimRight(plain, " ")
	rows[y] = "\x1b[7m" + line + "\x1b[0m" + plain[len(line):]

	return strings.Join(rows, "\n")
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

	var out strings.Builder

	for i := max(0, a.Y); i <= b.Y && i < len(rows); i++ {
		row := rows[i]
		if h := s.history; h != nil && h.rows != nil {
			row = ansi.Truncate(row, h.width, "")
		}

		left, right := selectedColumns(row, i, a, b)
		before := "\n"
		prose := false

		if h := s.history; h != nil && (h.rows != nil || i < h.height) {
			index := i
			if h.rows == nil {
				index += h.offset
			}

			if line, ok := h.prose[index]; ok {
				prose = true
				left = max(left, line.inset)
				right = min(right, line.end)
				before = line.before
			}
		}

		if i > max(0, a.Y) {
			out.WriteString(before)
		}

		part := ""
		if left < right {
			part = ansi.Cut(ansi.Strip(row), left, right)
		}

		if !prose {
			part = strings.TrimRight(part, " ")
		}

		out.WriteString(part)
	}

	return out.String()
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
	if c.keyboardTest != "" {
		return nil
	}

	if c.browser != nil {
		if c.view.MouseWheelEnabled {
			c.browser.mouse(m, c.view.MouseWheelDelta)
		}

		return nil
	}

	if (c.settingsPanel() || c.skillsPanel()) && m.Button != tea.MouseButtonWheelUp && m.Button != tea.MouseButtonWheelDown {
		if c.view.MouseWheelEnabled && m.Button == tea.MouseButtonLeft && m.Action == tea.MouseActionPress {
			c.selectRow(c.choiceCount(c.screenSize, 1), m.Y-2)
		}

		return nil
	}

	if c.statuslineEdit != nil {
		return c.statuslineMouse(m)
	}

	if c.view.MouseWheelEnabled && m.Button == tea.MouseButtonLeft && m.Action == tea.MouseActionPress {
		if c.statusRows() > 0 && m.Y == c.height-1 {
			return c.clickWidget(m.X)
		}

		if kind := c.activityHit(m.X, m.Y); kind != "" {
			return c.openRunning(kind)
		}
	}
	// Legacy X10 releases do not identify a button. Only accept one if
	// Toki already owns an active selection.
	legacyRelease := c.drag != nil && m.Action == tea.MouseActionRelease && m.Button == tea.MouseButtonNone
	if c.view.MouseWheelEnabled && (m.Button == tea.MouseButtonLeft || m.Button == tea.MouseButtonRight || legacyRelease) {
		return c.selectText(m)
	}

	var cmd tea.Cmd

	if c.view.MouseWheelEnabled && m.Action == tea.MouseActionPress && (m.Button == tea.MouseButtonWheelUp || m.Button == tea.MouseButtonWheelDown) {
		c.lineClick = lineClick{}

		c.flash = nil
		if c.drag != nil {
			delta := c.view.MouseWheelDelta
			if m.Button == tea.MouseButtonWheelUp {
				delta = -delta
			}

			c.drag.auto = nil
			if c.drag.history != nil {
				c.moveSelection(m, delta)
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
