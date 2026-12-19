package cli

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
)

type handoffResult struct {
	goal, brief string
	usage       agent.Usage
	err         error
}

func (c *chat) startHandoff(goal string) tea.Cmd {
	if !c.session.HasTurns() {
		c.add("! Handoff needs a completed turn")
		return nil
	}

	ctx, cancel := context.WithCancel(c.ctx)
	c.startPrompt = c.session.PromptTokens
	c.cancel = cancel
	c.stopping = false
	c.generating = true
	c.started = time.Now()

	return func() tea.Msg {
		brief, usage, err := c.agent.Handoff(ctx, goal)
		return handoffResult{goal, brief, usage, err}
	}
}

func (c *chat) finishHandoff(m handoffResult) {
	c.cancel()
	c.cancel = nil

	c.generating = false
	if c.stopping || errors.Is(m.err, context.Canceled) {
		c.add("Handoff cancelled")
		return
	}

	if m.err != nil {
		c.add("! " + m.err.Error())
		return
	}

	draft := "Goal: " + m.goal + "\n\nContext:\n" + strings.Map(clean, m.brief)
	if strings.Count(draft, "\n") >= 10000 {
		c.add("! Handoff too long for the editor")
		return
	}

	parent := c.session.ID()
	if err := c.branch(false); err != nil {
		c.add("! " + err.Error())
		return
	}

	c.session.Parent = parent

	c.add("Handoff · review and edit before sending" + tokenStats(m.usage))
	c.setInput(draft)
}
