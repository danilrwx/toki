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
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) branch(fork bool) error {
	var instructions string

	if !fork {
		text, err := c.workspace.Startup(c.startupSkills)
		if err != nil {
			return err
		}

		instructions = text
	}

	if err := c.saveDraft(); err != nil {
		return err
	}

	_, a, err := c.agent.Branch(fork, instructions)
	if err != nil {
		return err
	}

	c.open(a)

	if fork {
		c.add("Forked · history copied")
	}

	return nil
}

// A transition replaces all chat-local UI state, but retains terminal settings.
func (c *chat) open(a *agent.Agent) {
	c.agent.Session().Close()
	c.agent = a
	c.nextModel = nil
	c.stopLimits()
	c.codexLimits = agent.Limits{}
	c.cfg.ConfigureAgent(a)
	c.transcript = transcript{view: c.view, expanded: c.cfg.UI.ShowBash}
	c.view.SetContent("")
	c.view.GotoTop()
	c.inputState = inputState{editor: c.editor}
	c.sessions = nil
	c.warned = time.Time{}
	c.lastActive = time.Now()
	c.recapShown = false
	c.queue, c.queuePicker, c.queueDraft = nil, nil, nil
	c.steer.drain()
	c.steer.deliveredInputs()
	c.setInput("")
	c.showHistory()
	c.recoverDraft()
}

func (c *chat) showHistory() {
	c.lastAnswer = c.agent.Session().LastAnswer()
	if !c.agent.Session().HasTranscript() {
		return
	}

	c.thread = append(c.thread, entry{prefix: "·", text: "Resumed"})
	for item := range c.agent.Session().Transcript {
		switch item.Kind {
		case agent.UserEntry:
			c.history = append(c.history, agent.Input{Text: item.Text, Images: item.Images})
			c.thread = append(c.thread, promptEntry(item.Text, len(item.Images)))
		case agent.AnswerEntry:
			c.thread = append(c.thread, entry{text: strings.Map(terminal.Clean, item.Text)})
			if item.Reply != nil {
				c.thread = append(c.thread, entry{prefix: "stats", text: replyStatsLabel(*item.Reply)})
			}
		case agent.ModelEntry:
			c.thread = append(c.thread, entry{prefix: "·", text: "Model · " + strings.Map(terminal.Clean, item.Text)})
		case agent.FailureEntry:
			label := strings.Map(terminal.Clean, item.Text)
			if item.RanTool {
				label += " · commands may already have run"
			}

			c.thread = append(c.thread, entry{prefix: "!", text: label})
		case agent.ShellEntry:
			c.thread = append(c.thread, entry{prefix: "·", text: strings.Map(terminal.Clean, item.Text)})
		case agent.CommandEntry:
			c.recordCommand("$ " + strconv.Quote(item.Text))
		}
	}

	c.pos = len(c.history)
	c.reflow()
	c.view.GotoBottom()
}

func (c *chat) startAgent(s *agent.Session, model agent.Model, alias string, names []string) (*agent.Agent, error) {
	instructions, err := c.workspace.Startup(names)
	if err != nil {
		return nil, err
	}

	a, err := s.Start(model, alias, c.emit, instructions)
	if err == nil && c.cfg.UI.ResumeLastViewed {
		err = s.SelectOpened()
	}

	if err != nil {
		return nil, err
	}

	c.startupSkills = names

	return a, nil
}

func (c *chat) resume(id string) error {
	if err := c.saveDraft(); err != nil {
		return err
	}

	next, err := c.agent.Session().OpenSaved(id)
	if err != nil {
		return err
	}

	if next == c.agent.Session() {
		c.add("Already in this session")
		return nil
	}

	model, alias, err := c.cfg.SelectModel(next.Alias)
	if err != nil {
		next.Close()
		return err
	}

	a, err := c.startAgent(next, model, alias, nil)
	if err != nil {
		next.Close()
		return err
	}

	c.open(a)
	c.resumeRecap(time.Now())

	return nil
}

func (c *chat) resumePanel() bool {
	return c.cancel == nil && c.editIndex == 0 && c.picker == "" && len(c.images) == 0 && c.height >= 8 && c.width >= 32 && strings.HasPrefix(c.editor.Value(), "/resume ")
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

func (c *chat) sessionLabel(item choice, width int) string {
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

func (c *chat) treeTitlePreview(s agent.Summary) []string {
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

func (c *chat) resumeDetails() []string {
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

func (c *chat) resumeView() string {
	inner, _ := panelSize(c.width, c.height-1)

	title, toggle := "Resume session", "Tab Tree"
	if c.resumeTree {
		title, toggle = "Resume session · Tree", "Tab List"
	}

	hint := toggle + " · Enter Resume · Ctrl+R Preview · Ctrl+F Pin · Ctrl+T Rename · Esc Back"

	if c.renameID != "" {
		hint = "Enter Rename · Esc Cancel"
	}

	return c.choicePanel(title, strings.TrimPrefix(c.editor.Value(), "/resume "), hint, c.resumeDetails(), func(item choice) string { return c.sessionLabel(item, inner-3) })
}

func (c *chat) refreshListing(id string, err error) {
	if err != nil {
		c.panelNotice = singleLine(err.Error())
		return
	}

	c.sessions = nil
	c.suggest()
	c.selectSession(id)
}

func (c *chat) selectSession(id string) {
	for i, item := range c.menu {
		if item.value == "/resume "+id {
			c.selected = i
			break
		}
	}
}

func (c *chat) renameKey(k tea.KeyMsg) {
	switch k.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		c.renameID, c.renameText = "", ""
	case tea.KeyEnter:
		id, title := c.renameID, c.renameText
		c.renameID, c.renameText = "", ""
		c.refreshListing(id, c.sessionSource().RenameSaved(id, title))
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
