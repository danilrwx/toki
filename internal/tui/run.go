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
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
)

type operation uint8

const (
	idle operation = iota
	answering
	generatingBrief
	compacting
	askingAside
	refreshingCache
	runningShell
)

// These operations have no steering or queue consumer. Keep editing local
// until the writer finishes and the session is safe to inspect again.
func (op operation) draftOnly() bool {
	return op == runningShell || op == generatingBrief || op == compacting || op == askingAside
}

// The worker never waits for the UI. Sample its text at the UI tick rate.
type replyPreview struct {
	mu   sync.Mutex
	text strings.Builder
}

func (p *replyPreview) append(delta string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if delta == "" {
		p.text.Reset()
	} else {
		p.text.WriteString(delta)
	}
}

func (p *replyPreview) snapshot() string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.text.String()
}

type runState struct {
	shell             *shellResult
	pendingHandoff    *handoffResult
	submitted         *agent.Input
	committed         func() int
	retryWait         agent.RetryWait
	stream            *replyPreview
	operation         operation
	cancel            context.CancelFunc
	join              func() bool
	started           time.Time
	stopping, ranTool bool
	live              agent.Stats
}

// Bubble Tea can discard a queued Cmd or return before a running Cmd finishes.
// Once lets shutdown either prevent a late start or wait for the session writer.
func (c *chat) begin(kind operation, work func(context.Context) tea.Msg) tea.Cmd {
	c.endRecap()
	c.runningTitle = c.agent.Session().DisplayTitle()

	var cmd tea.Cmd

	c.runState, cmd = newRun(c.ctx, kind, work)

	return cmd
}

func newRun(parent context.Context, kind operation, work func(context.Context) tea.Msg) (runState, tea.Cmd) {
	ctx, cancel := context.WithCancel(parent)

	var once sync.Once

	join := func() (dropped bool) {
		once.Do(func() { dropped = true })
		return dropped
	}

	return runState{operation: kind, cancel: cancel, started: time.Now(), join: join}, func() tea.Msg {
		var msg tea.Msg

		once.Do(func() { msg = work(ctx) })

		return msg
	}
}

func (c *chat) finish() {
	if c.aside != nil {
		c.aside.cancel()
		c.aside.join()
		c.aside = nil
	}

	c.finishRun(false)
}

func (c *chat) finishRun(success bool) {
	r := &c.runState
	if r.cancel != nil {
		r.cancel()
	}

	dropped := r.join != nil && r.join()

	if r.committed != nil {
		rolledBack := c.agent.TakeCanceledInputs()
		c.steer.finish(r.committed(), r.submitted, rolledBack, !success && (dropped || !c.agent.CanRetry()))
		r.committed = nil
		r.submitted = nil
	}

	if c.aside == nil && c.questions != nil {
		if err := c.agent.FinishSideQuestions(); err != nil {
			c.add("! Save side question usage: " + err.Error())
		}

		c.questions = nil
	}

	r.cancel = nil
	r.join = nil
	r.operation = idle
	r.shell = nil
	r.stream = nil
}

// A pending tick also serves the next operation if the current one finishes first.
func (c *chat) schedulePulse() tea.Cmd {
	if c.cancel == nil || c.pulsePending {
		return nil
	}

	c.pulsePending = true

	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return tick{} })
}

func (c *chat) runTurn(input agent.Input) tea.Cmd {
	a := c.agent

	cmd := c.startAnswer(func(ctx context.Context, steer func() []agent.Input, preview func(string)) (string, error) {
		return a.StreamTurn(ctx, input, steer, preview)
	})
	if c.runningTitle.Source == agent.TitleID || a.Session().DraftOnly {
		c.runningTitle = agent.InputTitle(input)
	}

	return cmd
}

func (c *chat) startAnswer(work func(context.Context, func() []agent.Input, func(string)) (string, error)) tea.Cmd {
	a, retry, finished := c.agent, c.onRetry, c.onToolFinished
	c.questions = a.StartSideQuestions()
	stream := new(replyPreview)
	cmd := c.begin(answering, func(ctx context.Context) tea.Msg {
		start := time.Now()

		a.OnToolFinished(finished)
		defer a.OnToolFinished(nil)

		a.OnRetry(retry)
		defer a.OnRetry(nil)

		// A late cancellation cannot undo an answer the agent committed.
		answer, err := work(ctx, c.steer.Take, stream.append)

		return result{answer: answer, err: err, elapsed: time.Since(start)}
	})
	c.committed = a.Session().TrackInputs()
	c.stream = stream

	return cmd
}
