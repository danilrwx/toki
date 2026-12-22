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
	"context"
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

type handoffResult struct {
	goal, brief string
	usage       agent.Usage
	err         error
}

func (c *chat) startHandoff(goal string) tea.Cmd {
	if !c.agent.Session().HasTurns() {
		c.add("! Handoff needs a completed turn")
		return nil
	}

	a := c.agent

	c.pastes = nil
	c.restoreDraft()

	return c.begin(generatingBrief, func(ctx context.Context) tea.Msg {
		brief, usage, err := a.Handoff(ctx, goal)
		return handoffResult{goal, brief, usage, err}
	})
}

func (c *chat) finishHandoff(m handoffResult) {
	c.finish()
	// Keep the command available for retry only if the user has not started a draft.
	input := c.currentInput()
	if (c.stopping || m.err != nil) && input.Text == "" && len(input.Images) == 0 {
		c.setInput("/handoff " + c.foldPaste(m.goal))
	}

	if c.stopping || errors.Is(m.err, context.Canceled) {
		c.add("Handoff cancelled")
		return
	}

	if m.err != nil {
		c.add("! " + terminal.RequestError(m.err).Error())
		return
	}

	draft := "Goal: " + m.goal + "\n\nContext:\n" + strings.Map(terminal.Clean, m.brief)
	if strings.Count(draft, "\n") >= 10000 {
		c.add("! Handoff too long for the editor")
		return
	}

	instructions, err := c.workspace.Startup(c.startupSkills)
	if err != nil {
		c.add("! " + err.Error())
		return
	}

	_, child, err := c.agent.HandoffBranch(instructions)
	if err != nil {
		c.add("! " + err.Error())
		return
	}

	rest := c.recovered
	if c.queueDraft != nil {
		rest = append([]agent.Input{*c.queueDraft}, rest...)
	}

	if input.Text != "" || len(input.Images) > 0 {
		rest = append([]agent.Input{input}, rest...)
	}

	c.open(child)

	if len(rest) > 0 {
		c.recovered = rest
		c.add("More drafts to review · not queued")
	}

	c.add("Handoff · review and edit before sending" + tokenStats(m.usage))
	c.setInput(draft)
}

type asideResult struct {
	answer string
	usage  agent.Usage
	err    error
}

func (c *chat) askAside(question string) tea.Cmd {
	a := c.agent
	c.btw.start(question)

	if c.operation == answering && c.questions != nil {
		questions := c.questions
		side, cmd := newRun(c.ctx, askingAside, func(ctx context.Context) tea.Msg {
			answer, usage, err := questions.Ask(ctx, question)
			return asideResult{answer, usage, err}
		})
		c.aside = &side

		return cmd
	}

	return c.begin(askingAside, func(ctx context.Context) tea.Msg {
		answer, usage, err := a.SideQuestion(ctx, question)
		return asideResult{answer, usage, err}
	})
}
