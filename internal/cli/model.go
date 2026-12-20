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
	"net/url"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
)

func (c *chat) currentEffort() string {
	value := c.agent.Effort()
	if value == "" {
		return "default"
	}

	return value
}

func (c *chat) efforts() []string {
	levels := c.cfg.Models[c.agent.Session().Alias].Efforts
	if levels == nil {
		levels = []string{"low", "medium", "high"}
	}

	return append([]string{"default"}, levels...)
}

type modelChoice struct {
	alias    string
	model    agent.Model
	approved bool
}

func (c *chat) chooseModel(p modelChoice) tea.Cmd {
	needsApproval := false
	if !c.agent.ConnectionApproved(p.model) && !p.approved {
		// The running writer owns history; do not inspect it mid-turn.
		needsApproval = c.cancel != nil || c.editor.Value() != "" || len(c.images) > 0 || c.agent.NeedsConnectionApproval(p.model)
	}

	if needsApproval {
		c.confirmModel = &p
		if u, err := url.Parse(p.model.URL); err == nil && u.Host != "" {
			c.add("Share this chat with " + p.alias + " (" + u.Host + ")? · Y continue · Esc cancel")
		} else {
			c.add("Share this chat with " + p.alias + "? · Y continue · Esc cancel")
		}

		return nil
	}

	if c.cancel != nil {
		c.nextModel = &p
		c.add("Next model · " + p.alias)

		return nil
	}

	if !c.applyModel(p) {
		return nil
	}

	return c.pollLimits(time.Now(), 5*time.Minute)
}

func (c *chat) applyModel(p modelChoice) bool {
	changed := !c.agent.SameConnection(p.model)

	var err error
	if p.approved {
		err = c.agent.ApproveConnection(p.alias, p.model)
	} else {
		err = c.agent.SwitchModel(p.alias, p.model)
	}

	if err != nil {
		c.add("! " + err.Error())
		return false
	}

	if changed {
		c.stopLimits()
		c.codexLimits = agent.Limits{}
	}

	c.cfg.configureContext(c.agent)
	c.add("Model · " + p.alias)

	return true
}

func (c *chat) modelApproval(k string) tea.Cmd {
	p := c.confirmModel

	switch k {
	case "y", "Y", "n", "N", "esc":
		c.confirmModel = nil
		resume := c.resumeQueue
		c.resumeQueue = false

		var cmd tea.Cmd

		if k == "y" || k == "Y" {
			p.approved = true
			if resume {
				if !c.applyModel(*p) {
					return c.continueWork(false)
				}

				return tea.Batch(c.continueWork(true), c.pollLimits(time.Now(), 5*time.Minute))
			}

			cmd = c.chooseModel(*p)
		} else if resume {
			cmd = c.continueWork(true)
		}

		return cmd
	}

	return nil
}
