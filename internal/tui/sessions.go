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
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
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
	c.endRecap()
	c.childListening = nil
	c.taskListening = nil
	c.taskPanel = nil
	c.agentPanel = nil
	c.taskReady = false
	c.routes = nil

	if c.tasks != nil {
		c.resetTasks(a)
	}

	c.agent.Session().Close()

	c.agent = a
	if c.onDiag != nil {
		a.OnDiagnostic(c.onDiag)
	}

	c.btw = asidePanel{}
	c.nextModel = nil
	c.stopLimits()
	c.codexLimits = agent.Limits{}

	a.SetInteractive()
	c.workspace.Usage.Chat = a.Session().ID()
	c.workspace.Tool, c.workspace.Command = c.cfg.BindSkills(c.workspace.SkillDir, c.workspace.Load)
	a.Configure(c.cfg.AgentSettings(a.Session().Alias))
	c.transcript = transcript{view: c.view, expanded: c.cfg.UI.ShowBash, toolDetails: c.cfg.UI.ShowBash && c.cfg.UI.Appearance.DetailedTools, noColor: c.cfg.NoColor, appearance: c.cfg.UI.Appearance, palette: c.palette, codeBackground: c.codeBackground, promptBackground: c.promptBackground}
	c.view.SetContent("")
	c.view.GotoTop()
	c.composer = composer{editor: c.editor}
	c.sessions = nil
	c.panelNotice = ""
	c.closeBrowser()
	c.warned = time.Time{}
	c.lastActive = time.Now()
	c.recapShown = false
	c.queue, c.queuePicker = nil, nil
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

	if !c.appearance.HideResume {
		c.thread = append(c.thread, entry{prefix: "·", text: "Resumed"})
	}

	c.agent.Session().WalkTranscript(true, func(item agent.Entry) bool {
		if item.Kind == agent.UserEntry {
			c.history = append(c.history, agent.Input{Text: item.Text, Images: item.Images})
		}

		c.appendHistoryEntry(item)

		return true
	})

	c.pos = len(c.history)
	c.refreshChildren()
	c.reflow()
	c.view.GotoBottom()
}

func (c *chat) startAgent(s *agent.Session, model agent.Model, alias string, names []string) (*agent.Agent, error) {
	w := c.workspace

	changed := s.WorkingDirectory() != c.cfg.Paths.Project
	if changed {
		var err error

		w, err = c.prepareDirectory(s.WorkingDirectory())
		if err != nil {
			return nil, err
		}
	}

	instructions, err := w.Startup(names)
	if err != nil {
		return nil, err
	}

	a, err := s.StartWithPolicy(model, alias, c.emit, instructions, c.cfg.OpenPolicy())
	if err != nil {
		return nil, err
	}

	if changed {
		c.useDirectory(s.WorkingDirectory(), w)
	}

	c.startupSkills = names

	return a, nil
}

func (c *chat) resumeFrom(base *agent.Session, id, chosen string) error {
	if err := c.saveDraft(); err != nil {
		return err
	}

	next, err := base.OpenSaved(id)
	if err != nil {
		return err
	}

	if next == c.agent.Session() {
		c.add("Already in this session")
		return nil
	}

	if next.NeedsImportModel() && chosen == "" {
		next.Close()
		c.setInput("/model ")
		c.importChatID = id
		c.importProject = next.ProjectDirectory()

		return nil
	}

	if !next.NeedsImportModel() {
		chosen = next.Alias
	}

	model, alias, err := c.cfg.SelectModel(chosen)
	if err == nil && next.NeedsImportModel() {
		err = next.BindImport(model, alias)
	}

	if err != nil {
		next.Close()
		return err
	}

	a, err := c.startAgent(next, model, alias, nil)
	if err != nil {
		next.Close()
		return err
	}

	changed := next.WorkingDirectory() != c.agent.Session().WorkingDirectory()
	c.open(a)

	if changed || next.DirectoryFallback() {
		label := "Directory · "
		if next.DirectoryFallback() {
			label = "Worktree unavailable · using "
		}

		c.add(label + singleLine(next.WorkingDirectory()))
	}

	c.resumeRecap(time.Now())

	return nil
}

func (c *chat) closeBrowser() {
	if c.browser != nil && c.browser.preview != nil {
		c.browser.preview.stopRecap()
	}

	c.browser = nil
}

func (c *chat) browserKey(k tea.KeyMsg) tea.Cmd {
	b := c.browser
	if cmd, handled := b.key(k); handled {
		return cmd
	}

	switch k.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		c.restoreDraft()
	case tea.KeyEnter:
		if c.pasting {
			return nil
		}

		if id := b.selectedID(); id != "" {
			base, err := b.selectedBase()
			if err != nil {
				b.panelNotice = singleLine(err.Error())
				return nil
			}

			c.recordSlashUsage("/resume", time.Now())
			c.restoreDraft()

			if err := c.resumeFrom(base, id, ""); err != nil {
				c.add("! " + err.Error())
			} else {
				return c.refreshGit()
			}
		}
	}

	return nil
}

// Only the writer can inspect mutable session metadata during an operation.
func (c *chat) sessionTitle() agent.SessionTitle {
	if c.cancel != nil {
		return c.runningTitle
	}

	return c.agent.Session().DisplayTitle()
}

func (c *chat) editSessionTitle() {
	title := c.sessionTitle()
	if title.Text == "--reset" {
		title.Text = ""
	}

	c.setInput("/rename " + editableTitle(title.Text, title.Source))
}

func (c *chat) renameSession(value string) {
	s := c.agent.Session()

	var err error
	if value == "--reset" {
		err = s.ResetTitle()
	} else {
		err = s.Rename(value)
	}

	if err != nil {
		c.add("! " + err.Error())
		return
	}

	c.sessions = nil
	c.add("Session · " + singleLine(s.DisplayTitle().Text))
}

func (c *chat) showSession() {
	s := c.agent.Session()
	title := s.DisplayTitle()

	info := fmt.Sprintf("Title       %s\nSource      %s\nDirectory   %s", singleLine(title.Text), title.Source, singleLine(s.WorkingDirectory()))
	if title.Source == agent.TitleManual {
		auto := s.AutoTitle()
		info += fmt.Sprintf("\nAuto title  %s (%s)", singleLine(auto.Text), auto.Source)
	}

	recap := "None"
	if text, current := s.SavedRecap(); current {
		recap = "Up to date"
	} else if text != "" {
		recap = "Earlier exchange"
	}

	c.add(fmt.Sprintf("%s\nID          %s\nModel       %s · %s\nMessages    %d\nRecap       %s", info, s.ID(), s.Alias, c.cfg.Models[s.Alias].ID, s.MessageCount(), recap))
}
