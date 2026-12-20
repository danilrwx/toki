// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
)

type sessionListing struct {
	sessions             []agent.Summary
	resumeTree           bool
	renameID, renameText string
}

// The host supplies its list cursor and filter. Only the host opens a chat.
type sessionBrowser struct {
	*choiceList
	*sessionListing
	source     *agent.Session
	ctx        context.Context
	query      string
	statsPanel *statsPanel
}

func (c *chat) browser() *sessionBrowser {
	return &sessionBrowser{
		choiceList: &c.choiceList, sessionListing: &c.sessionListing,
		source: c.agent.Session(), ctx: c.ctx, statsPanel: c.statsPanel,
		query: strings.TrimPrefix(c.editor.Value(), "/resume "),
	}
}

func (c *sessionBrowser) filter(query string) {
	c.query = query
	c.menu = sessionChoices(c.sessions, query, c.resumeTree, false)
	c.selected = 0
}

func (c *sessionBrowser) selectedID() string {
	if len(c.menu) == 0 {
		return ""
	}

	return strings.TrimPrefix(c.menu[c.selected].value, "/resume ")
}

func (c *sessionBrowser) key(k tea.KeyMsg) (tea.Cmd, bool) {
	c.panelNotice = ""
	if c.renameID != "" {
		c.renameKey(k)
		return nil, true
	}

	if k.Alt || k.Paste {
		return nil, false
	}

	id := c.selectedID()

	switch k.Type {
	case tea.KeyCtrlU:
		c.filter("")
	case tea.KeyTab:
		c.resumeTree = !c.resumeTree
		c.filter(c.query)
		c.selectSession(id)
	case tea.KeyCtrlR:
		return c.previewSession(), true
	case tea.KeySpace:
		if c.query != "" || id == "" {
			return nil, false
		}

		return c.previewSession(), true
	case tea.KeyCtrlF:
		if id != "" {
			c.refreshListing(id, c.source.TogglePin(id))
		}
	case tea.KeyCtrlT:
		c.renameID, c.renameText = id, ""
	case tea.KeyUp, tea.KeyCtrlP, tea.KeyDown, tea.KeyCtrlN:
		step := 1
		if k.Type == tea.KeyUp || k.Type == tea.KeyCtrlP {
			step = -1
		}

		if n := len(c.menu); n > 0 {
			c.selected = (c.selected + step + n) % n
		}
	case tea.KeyPgUp, tea.KeyPgDown:
		step := max(1, c.choiceCount(len(c.resumeDetails())))
		if k.Type == tea.KeyPgUp {
			step = -step
		}

		c.selected = max(0, min(len(c.menu)-1, c.selected+step))
	default:
		return nil, false
	}

	return nil, true
}

func (c *sessionBrowser) mouse(m tea.MouseMsg) {
	if m.Action != tea.MouseActionPress || len(c.menu) == 0 || c.renameID != "" {
		return
	}

	switch m.Button {
	case tea.MouseButtonLeft:
		n := c.choiceCount(len(c.resumeDetails()))
		if row := m.Y - 2; row >= 0 && row < n {
			c.selected = c.menuStart(n) + row
		}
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

func (c *sessionBrowser) sessionLabel(item choice, width int) string {
	text := singleLine(item.detail)
	if !c.resumeTree {
		return text
	}

	id := strings.TrimPrefix(item.value, "/resume ")
	for _, s := range c.sessions {
		if s.ID != id {
			continue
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

	available, _ := treeColumns(s, inner-3)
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
	detail := "Filter by title, model or ID"

	var preview []string

	if len(c.menu) > 0 {
		id := strings.TrimPrefix(c.menu[c.selected].value, "/resume ")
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
		hint = "Enter Rename · Esc Cancel"
	}

	return c.choicePanel(title, c.query, hint, c.resumeDetails(), func(item choice) string { return c.sessionLabel(item, inner-3) })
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
		if item.value == "/resume "+id {
			c.selected = i
			break
		}
	}
}

func (c *sessionBrowser) renameKey(k tea.KeyMsg) {
	switch k.Type {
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
