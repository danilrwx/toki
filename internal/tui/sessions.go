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
	c.panelNotice = ""
	c.renameID, c.renameText = "", ""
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

func (c *chat) resumePanel() bool { return c.height >= 8 && c.width >= 32 && c.browsingSessions() }

func (c *chat) browsingSessions() bool {
	return c.cancel == nil && c.editIndex == 0 && c.picker == "" && len(c.images) == 0 && strings.HasPrefix(c.editor.Value(), "/resume ")
}
