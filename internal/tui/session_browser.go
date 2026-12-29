// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

// Both hosts send keys to this browser and consume the selected session ID.
type sessionBrowser struct {
	screenSize
	choiceList
	sessions             []agent.Summary
	today                time.Time
	resumeTree           bool
	renameID, renameText string
	source               *agent.Session
	ctx                  context.Context
	query                string
	preview              *sessionPreview
}

func newSessionBrowser(ctx context.Context, source *agent.Session, list []agent.Summary, size screenSize) *sessionBrowser {
	return &sessionBrowser{ctx: ctx, source: source, sessions: list, screenSize: size}
}

func (c *sessionBrowser) view(status string) string {
	if c.width < 32 || c.height < 8 {
		return "Enlarge terminal · Esc exits"
	}

	if c.preview != nil {
		if c.width >= 96 {
			return c.splitRecap()
		}

		return c.preview.recapView(c.width, c.height)
	}

	return c.resumeView() + status
}

func (c *sessionBrowser) filter(query string) {
	c.query = query
	c.kind = "chats"
	c.menu = sessionChoices(c.sessions, query, c.resumeTree, false)

	c.grouped = nil
	if !c.resumeTree {
		c.today = c.groupSessions(c.sessions, time.Now(), true, query)
	}

	c.selected = 0
}

func (c *sessionBrowser) selectedID() string {
	if len(c.menu) == 0 {
		return ""
	}

	return c.menu[c.selected].value
}

func (c *sessionBrowser) key(k tea.KeyMsg) (tea.Cmd, bool) {
	if c.width < 32 || c.height < 8 {
		return nil, k.Type != tea.KeyEsc && k.Type != tea.KeyCtrlC
	}

	if c.preview != nil {
		if c.preview.recapKey(k) {
			c.preview = nil
		}

		return nil, true
	}

	c.panelNotice = ""
	if c.renameID != "" {
		c.renameKey(k)
		return nil, true
	}

	if k.Alt {
		return nil, true
	}

	id := c.selectedID()

	switch k.Type {
	case tea.KeyCtrlU:
		c.filter("")
	case tea.KeyRunes:
		c.filter(c.query + singleLine(string(k.Runes)))
	case tea.KeyBackspace:
		if r := []rune(c.query); len(r) > 0 {
			c.filter(string(r[:len(r)-1]))
		}
	case tea.KeyTab:
		c.resumeTree = !c.resumeTree
		c.filter(c.query)
		c.selectSession(id)
	case tea.KeyCtrlR:
		return c.previewSession(), true
	case tea.KeySpace:
		if c.query != "" || id == "" {
			c.filter(c.query + " ")
			return nil, true
		}

		return c.previewSession(), true
	case tea.KeyCtrlF:
		if id != "" {
			c.refreshListing(id, c.source.TogglePin(id))
		}
	case tea.KeyCtrlT:
		c.renameID, c.renameText = id, ""
		for _, s := range c.sessions {
			if s.ID == id {
				c.renameText = editableTitle(s.Title, s.TitleSource)
				break
			}
		}
	case tea.KeyUp, tea.KeyCtrlP, tea.KeyDown, tea.KeyCtrlN:
		step := 1
		if k.Type == tea.KeyUp || k.Type == tea.KeyCtrlP {
			step = -1
		}

		if n := len(c.menu); n > 0 {
			c.selected = (c.selected + step + n) % n
		}
	case tea.KeyPgUp, tea.KeyPgDown:
		step := max(1, c.choiceCount(c.screenSize, len(c.resumeDetails())))
		if k.Type == tea.KeyPgUp {
			step = -step
		}

		c.selected = max(0, min(len(c.menu)-1, c.selected+step))
	default:
		return nil, false
	}

	return nil, true
}

func (c *sessionBrowser) mouse(m tea.MouseMsg, scrollLines int) {
	if c.width < 32 || c.height < 8 {
		return
	}

	if c.preview != nil {
		switch m.Button {
		case tea.MouseButtonWheelUp:
			c.preview.offset = max(0, c.preview.offset-scrollLines)
		case tea.MouseButtonWheelDown:
			c.preview.offset += scrollLines
		}

		return
	}

	if m.Action != tea.MouseActionPress || len(c.menu) == 0 || c.renameID != "" {
		return
	}

	switch m.Button {
	case tea.MouseButtonLeft:
		n := c.choiceCount(c.screenSize, len(c.resumeDetails()))
		c.selectRow(n, m.Y-2)
	case tea.MouseButtonWheelUp:
		c.selected = max(0, c.selected-1)
	case tea.MouseButtonWheelDown:
		c.selected = min(len(c.menu)-1, c.selected+1)
	}
}

// Keep the metadata columns together even on very wide terminals.
func treeColumns(s agent.Summary, width int) (int, string) {
	meta := "#" + shortSessionID(s.ID)

	if width >= 72 {
		date := "—"
		if !s.Updated.IsZero() {
			date = s.Updated.Local().Format("02 Jan 15:04")
		}

		alias := ansi.Truncate(singleLine(s.Alias), 18, "…")
		meta = alias + strings.Repeat(" ", 18-ansi.StringWidth(alias)) + "  " + date + strings.Repeat(" ", 12-ansi.StringWidth(date)) + "  " + meta
	}

	return min(110, width-2-ansi.StringWidth(meta)), meta
}

func sessionTitle(s agent.Summary) string {
	title := singleLine(s.Title)
	if title == "" {
		title = "Untitled chat"
	}

	if s.Running {
		title = "Unfinished · " + title
	} else if s.Draft {
		title = "Draft · " + title
	}

	if s.Current {
		title = "● " + title
	}

	if s.Pinned {
		title = "★ " + title
	}

	return title
}

func (c *sessionBrowser) sessionLabel(item choice, width int) string {
	text := singleLine(item.detail)

	id := item.value
	for _, s := range c.sessions {
		if s.ID != id {
			continue
		}

		if !c.resumeTree {
			date := ""
			if !s.Updated.IsZero() {
				date = s.Updated.Local().Format("15:04")
				if s.Pinned || s.Updated.Before(c.today.AddDate(0, 0, -1)) {
					date = s.Updated.Local().Format("02 Jan 15:04")
				}
			}

			alias := ansi.Truncate(singleLine(s.Alias), width/3, "…")

			return columns(text, terminal.Dim.Render(strings.TrimSpace(alias+"  "+date)), width)
		}

		available, meta := treeColumns(s, width)
		if available < 1 {
			return text
		}

		text = ansi.Truncate(text, available, "…")

		return text + strings.Repeat(" ", available-ansi.StringWidth(text)+2) + meta
	}

	return text
}

func (c *sessionBrowser) treeTitlePreview(s agent.Summary) []string {
	inner, body := panelSize(c.width, c.height-1)
	limit := min(3, body-5) // Leave room for the filter, two choices, divider and metadata.

	available, _ := treeColumns(s, inner-selectionWidth)
	if limit < 1 || ansi.StringWidth(c.menu[c.selected].detail) <= available {
		return nil
	}

	lines := strings.Split(ansi.Wrap(singleLine(s.Title), inner, ""), "\n")
	if len(lines) > limit {
		lines = lines[:limit]
		lines[limit-1] = ansi.Truncate(lines[limit-1]+"…", inner, "…")
	}

	return lines
}

func (c *sessionBrowser) resumeDetails() []string {
	detail := "Filter by title, recap, model or ID"

	var preview []string

	if len(c.menu) > 0 {
		id := c.menu[c.selected].value
		for _, s := range c.sessions {
			if s.ID == id {
				detail = singleLine(s.Alias) + " · #" + s.ID + " " + usageFooter(s.Total) + " " + costLabel(s.Total)

				if c.resumeTree {
					preview = c.treeTitlePreview(s)

					relation := "Root session"
					if s.Parent != "" {
						relation = "Parent: #" + shortSessionID(s.Parent)
						for _, parent := range c.sessions {
							if parent.ID == s.Parent && parent.Title != "" {
								relation += " " + singleLine(parent.Title)
								break
							}
						}
					}

					detail = relation + " · " + s.Updated.Local().Format("02 Jan 15:04") + " · " + detail
				}

				if s.RecapText != "" && c.height >= 12 && c.renameID == "" {
					preview = append(preview, "Recap · "+singleLine(s.RecapText))
				}

				break
			}
		}
	}

	if c.panelNotice != "" {
		detail = c.panelNotice
	}

	if c.renameID != "" {
		detail = "New title: " + c.renameText + "▏"
	}

	return append(preview, detail)
}

func (c *sessionBrowser) resumeView() string {
	inner, _ := panelSize(c.width, c.height-1)

	title, toggle := "Resume session", "Tab Tree"
	if c.resumeTree {
		title, toggle = "Resume session · Tree", "Tab List"
	}

	hint := toggle + " · Enter Resume · Ctrl+R Preview · Ctrl+F Pin · Ctrl+T Rename · Esc Back"

	if c.renameID != "" {
		hint = "Enter Rename · Ctrl+U Clear · Esc Cancel"
	}

	return c.choicePanel(c.screenSize, title, c.query, hint, c.resumeDetails(), func(item choice) string { return c.sessionLabel(item, inner-selectionWidth) })
}

func (c *sessionBrowser) refreshListing(id string, err error) {
	if err != nil {
		c.panelNotice = singleLine(err.Error())
		return
	}

	list, err := c.source.List()
	if err != nil {
		c.panelNotice = singleLine(err.Error())
		return
	}

	c.sessions = list
	c.filter(c.query)
	c.selectSession(id)
}

func (c *sessionBrowser) selectSession(id string) {
	for i, item := range c.menu {
		if item.value == id {
			c.selected = i
			break
		}
	}
}

// A clipped prompt can exceed the manual title limit by the final ellipsis.
func editableTitle(text string, source agent.TitleSource) string {
	if source == agent.TitleID {
		return ""
	}

	text = singleLine(text)
	if len(text) > 512 {
		end := 512 - len("…")
		for !utf8.RuneStart(text[end]) {
			end--
		}

		text = text[:end] + "…"
	}

	return text
}

func (c *sessionBrowser) renameKey(k tea.KeyMsg) {
	switch k.Type {
	case tea.KeyCtrlU:
		c.renameText = ""
	case tea.KeyEsc, tea.KeyCtrlC:
		c.renameID, c.renameText = "", ""
	case tea.KeyEnter:
		id, title := c.renameID, c.renameText
		c.renameID, c.renameText = "", ""
		c.refreshListing(id, c.source.RenameSaved(id, title))
	case tea.KeyBackspace:
		if text := []rune(c.renameText); len(text) > 0 {
			c.renameText = string(text[:len(text)-1])
		}
	case tea.KeySpace, tea.KeyRunes:
		text := singleLine(string(k.Runes))
		if k.Type == tea.KeySpace {
			text = " "
		}

		if len(c.renameText)+len(text) <= 512 {
			c.renameText += text
		}
	}
}
