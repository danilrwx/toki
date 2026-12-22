// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"math"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/terminal"
)

type asideEntry struct{ question, answer, stats string }

type asidePanel struct {
	entries              []asideEntry
	index, offset, width int
	expanded, hidden     bool
	lines                []string
}

func (p *asidePanel) start(question string) {
	p.entries = append(p.entries, asideEntry{question: strings.Map(terminal.Clean, question)})
	p.index = len(p.entries) - 1
	p.hidden, p.expanded = false, false
	p.offset, p.width = 0, 0
}

func (p *asidePanel) finish(m asideResult, stopped bool) {
	if len(p.entries) == 0 {
		return
	}

	e := &p.entries[len(p.entries)-1]

	switch {
	case stopped:
		e.answer = "Side question cancelled"
	case m.err != nil:
		e.answer = "! " + terminal.RequestError(m.err).Error()
	default:
		e.answer = strings.Map(terminal.Clean, m.answer)
	}

	e.stats = tokenStats(m.usage)

	p.width = 0
	if p.hidden && !stopped {
		p.hidden = false
	}
}

func (p *asidePanel) body(width int) []string {
	if p.width != width {
		e := p.entries[p.index]

		answer := e.answer
		if answer == "" {
			answer = "Thinking…"
		}

		text := terminal.Markdown(answer, width)
		p.lines = strings.Split(ansi.Hardwrap(text, width, true), "\n")
		p.width = width
	}

	return p.lines
}

// Reserve space below the transcript, without taking focus from the draft.
func (c *chat) asideRows(base int) int {
	p := &c.btw
	if len(p.entries) == 0 || p.hidden || c.width < 12 {
		return 0
	}

	room := min(9, c.height/3, c.height-base-3)
	if room < 4 {
		return max(0, min(1, room))
	}

	return min(room, len(p.body(c.width-4))+3)
}

func (p *asidePanel) preview(width, height int) []string {
	e := p.entries[p.index]

	if height == 1 {
		return []string{terminal.Accent.Render(ansi.Truncate("/btw · F4 open", width, "…"))}
	}

	body := p.body(width - 4)

	title := "/btw · F4 expand"
	if len(body) > height-3 {
		title += " · more ↓"
	}

	rows := []string{panelTop(title+e.stats, width), panelRow(terminal.Dim.Render(strings.Join(strings.Fields(e.question), " ")), width)}
	for _, line := range body[:min(len(body), height-3)] {
		rows = append(rows, panelRow(line, width))
	}

	return append(rows, panelBottom(width))
}

func (p *asidePanel) view(width, height int) string {
	inner, n := panelSize(width, height)
	e := p.entries[p.index]
	body := p.body(inner)
	question := ansi.Hardwrap(terminal.Accent.Render(strings.ReplaceAll(e.question, "\t", "    ")), inner, true)
	rows := append(strings.Split(question+"\n", "\n"), body...)
	p.offset = max(0, min(p.offset, len(rows)-n))
	title := fmt.Sprintf("/btw · %d/%d%s", p.index+1, len(p.entries), e.stats)

	hint := "Esc hide · F4 shrink · ↑↓ scroll"
	if len(p.entries) > 1 {
		hint += " · ←→ questions"
	}

	return panelScreen(title, rows[p.offset:], hint, width, height)
}

func (p *asidePanel) key(k tea.KeyMsg, height int) {
	if k.Paste {
		return
	}

	switch k.String() {
	case "esc", "ctrl+c", "q":
		p.expanded, p.hidden = false, true
	case "f4", "enter":
		p.expanded = false
	case "up":
		p.offset--
	case "down":
		p.offset++
	case "pgup":
		p.offset -= max(1, height-3)
	case "pgdown":
		p.offset += max(1, height-3)
	case "home":
		p.offset = 0
	case "end":
		p.offset = math.MaxInt / 2
	case "left", "right":
		step := 1
		if k.String() == "left" {
			step = -1
		}

		p.index = min(len(p.entries)-1, max(0, p.index+step))
		p.width, p.offset = 0, 0
	}
}
