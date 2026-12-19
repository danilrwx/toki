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
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/agent"
)

func (c *chat) currentEffort() string {
	value := c.cfg.Models[c.session.Alias].Reasoning
	if c.session.Effort != nil {
		value = *c.session.Effort
	}

	if value == "" {
		return "default"
	}

	return value
}

func (c *chat) efforts() []string {
	levels := c.cfg.Models[c.session.Alias].Efforts
	if levels == nil {
		levels = []string{"low", "medium", "high"}
	}

	return append([]string{"default"}, levels...)
}

func (c *chat) branch(fork bool) error {
	next, a, err := c.agent.Branch(fork, c.instructions)
	if err != nil {
		return err
	}

	c.open(next, a)

	if fork {
		c.add("Forked · history copied")
	} else {
		c.add("New chat")
	}

	return nil
}

func usageReport(total, last agent.Usage) string {
	var lines []string

	for _, part := range []struct {
		name string
		u    agent.Usage
	}{{"Last turn", last}, {"Session", total}} {
		u := part.u
		if u.Requests == 0 {
			continue
		}

		lines = append(lines, fmt.Sprintf("%s · %d responses", part.name, u.Requests))
		if !u.Complete {
			lines = append(lines, "Token usage incomplete")
			continue
		}

		lines = append(lines, fmt.Sprintf("Input %d · output %d · total %d", u.Input, u.Output, u.Input+u.Output))
		cache := "Cache — · without cache read —"

		if u.CacheKnown {
			hit := ""
			if u.Input > 0 {
				hit = fmt.Sprintf(" (%.1f%%)", 100*float64(u.Cached)/float64(u.Input))
			}

			cache = fmt.Sprintf("Cache read %d%s · fresh input %d · without cache read %d", u.Cached, hit, u.Input-u.Cached, u.Input-u.Cached+u.Output)
		}

		cost := "—"
		if u.CostKnown {
			cost = fmt.Sprintf("$%.6f", u.Cost)
		}

		lines = append(lines, cache, "Estimated API cost "+cost)
	}

	if len(lines) == 0 {
		return "No usage reported yet"
	}

	return strings.Join(lines, "\n")
}

// A provider change needs a pristine chat with a fresh output directory.
// Never carry over a draft, skills or references to the new connection.
func (c *chat) switchModel(alias string, m agent.Model) error {
	err := c.agent.SwitchModel(alias, m)
	if err == nil || m.Provider == "" || c.session.HasTurns() || c.session.Parent != "" || c.instructions != "" || c.editor.Value() != "" {
		return err
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	next, err := agent.OpenSession(home, false)
	if err != nil {
		return err
	}

	a, err := next.Start(m, alias, c.log, "")
	if err != nil {
		next.Close()
		return err
	}

	c.open(next, a)

	return nil
}

// A transition replaces all chat-local UI state, but retains terminal settings.
func (c *chat) open(next *agent.Session, a *agent.Agent) {
	c.session.Close()
	c.session, c.agent = next, a
	c.cfg.configureAgent(a)
	c.transcript = transcript{view: c.view}
	c.view.SetContent("")
	c.view.GotoTop()
	c.inputState = inputState{editor: c.editor}
	c.sessions = nil
	c.warned = time.Time{}
	c.queue, c.pending = nil, nil
	c.steer.Take()
	c.setInput("")
	c.showHistory()
}
