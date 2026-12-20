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

package cli

import (
	"context"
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
	refreshingCache
)

type runState struct {
	operation         operation
	cancel            context.CancelFunc
	join              func()
	started           time.Time
	stopping, ranTool bool
	live              agent.Stats
}

// Bubble Tea can discard a queued Cmd or return before a running Cmd finishes.
// Once lets shutdown either prevent a late start or wait for the session writer.
func (c *chat) begin(kind operation, work func(context.Context) tea.Msg) tea.Cmd {
	ctx, cancel := context.WithCancel(c.ctx)

	var once sync.Once

	c.runState = runState{operation: kind, cancel: cancel, started: time.Now(), join: func() { once.Do(func() {}) }}

	return func() tea.Msg {
		var msg tea.Msg

		once.Do(func() { msg = work(ctx) })

		return msg
	}
}

func (r *runState) finish() {
	if r.cancel != nil {
		r.cancel()
	}

	if r.join != nil {
		r.join()
	}

	r.cancel = nil
	r.join = nil
	r.operation = idle
}

func pulse() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return tick{} })
}

func (c *chat) runTurn(input agent.Input) tea.Cmd {
	a := c.agent

	return c.begin(answering, func(ctx context.Context) tea.Msg {
		start := time.Now()

		answer, err := a.TurnWithSteering(ctx, input, c.steer.Take)
		if err == nil {
			err = ctx.Err()
		}

		return result{answer: answer, err: err, elapsed: time.Since(start)}
	})
}
