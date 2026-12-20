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
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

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

const shareModelAction = "Switch & share chat → "

func (c *chat) sharesChat(m agent.Model) bool {
	// The running writer owns history; do not inspect it mid-turn.
	if c.cancel != nil || c.draft != nil && (c.draft.Text != "" || len(c.draft.Images) > 0) {
		return !c.agent.ConnectionApproved(m)
	}

	return c.agent.NeedsConnectionApproval(m)
}

func (c *chat) selectModel(arg string) tea.Cmd {
	_, known := c.cfg.Models[arg]

	model, alias, err := c.cfg.SelectModel(arg)
	if err != nil {
		c.restoreDraft()
		c.add("! " + err.Error())

		return nil
	}

	p := modelChoice{alias: alias, model: model, approved: c.sharesChat(model)}
	if p.approved {
		if !known || !c.modelMenu() || len(c.menu) == 0 {
			// A typed model reference can resolve to a model not yet listed.
			c.setInput("/model " + alias)
			return nil
		}

		if c.visible() == 0 || c.width <= 3+ansi.StringWidth(shareModelAction) {
			c.add("Enlarge the terminal to see the share action")
			return nil
		}
	}

	c.restoreDraft()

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

	c.cfg.ConfigureContext(c.agent)
	c.add("Model · " + p.alias)

	return true
}

func (c *chat) markDefaultModel() {
	name := strings.TrimPrefix(c.menu[c.selected].value, "/model ")
	if err := c.cfg.SaveDefaultModel(name); err != nil {
		c.add("! Default model: " + err.Error())
		return
	}

	c.suggest()

	for i, item := range c.menu {
		if item.value == "/model "+name {
			c.selected = i
			break
		}
	}

	c.add("Default model · " + name)
}
