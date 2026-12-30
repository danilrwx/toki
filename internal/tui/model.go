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
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) currentEffort() string {
	value := c.agent.Effort()
	if value == "" {
		return "default"
	}

	return value
}

func (c *chat) efforts() []string { return effortLevels(c.cfg.Models[c.agent.Session().Alias]) }
func effortLevels(m agent.Model) []string {
	levels := m.Efforts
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

func (c *chat) sharesChat(m agent.Model) bool {
	// The running writer owns history; do not inspect it mid-turn.
	if c.cancel != nil || c.draft != nil && (c.draft.Text != "" || len(c.draft.Images) > 0) {
		return !c.agent.ConnectionApproved(m)
	}

	return c.agent.NeedsConnectionApproval(m)
}

func (c *chat) selectModel(arg string) tea.Cmd {
	model, alias, err := c.cfg.SelectModel(arg)
	if err != nil {
		c.restoreDraft()
		c.add("! " + err.Error())

		return nil
	}

	if id := c.importChatID; id != "" {
		if !c.modelMenu() || len(c.menu) == 0 || c.menu[c.selected].value != "/model "+alias {
			return nil
		}

		project := c.importProject
		c.restoreDraft()

		base, err := c.agent.Session().ProjectBase(project)
		if err == nil {
			err = c.resumeFrom(base, id, alias)
		}

		if err != nil {
			c.add("! " + err.Error())
		}

		return nil
	}

	p := modelChoice{alias: alias, model: model, approved: c.sharesChat(model)}
	// Only an explicit /model target or a visible picker selection can move history.
	if p.approved {
		_, typed, _ := strings.Cut(c.editor.Value(), " ")

		selected := c.visible() > 0 && len(c.menu) > 0 && c.menu[c.selected].value == "/model "+alias
		if !c.modelMenu() || (typed != alias && !selected) {
			c.setInput("/model " + alias)
			return nil
		}
	}

	effort := ""
	if c.effortAlias == alias && slices.Contains(effortLevels(model), c.effortValue) {
		effort = c.effortValue
	}

	c.restoreDraft()

	if c.cancel != nil {
		c.nextModel = &p
		if effort != "" {
			c.nextEffort = &effort
		}

		return nil
	}

	if !c.applyModel(p) {
		return nil
	}

	if effort != "" {
		if effort == "default" {
			effort = ""
		}

		if err := c.agent.SetEffort(effort); err != nil {
			c.add("! " + err.Error())
		}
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
		if c.tasks != nil {
			c.resetTasks(c.agent)
		}

		c.stopLimits()
		c.codexLimits = agent.Limits{}
	}

	c.recentModels = slices.DeleteFunc(c.recentModels, func(id string) bool { return id == p.alias })
	c.recentModels = append([]string{p.alias}, c.recentModels...)
	c.recentModels = c.recentModels[:min(5, len(c.recentModels))]
	c.applyContextPolicy()
	c.applyDelegation()

	return true
}

func (c *chat) markRecapModel() tea.Cmd {
	previous := c.confirmRecapModel
	c.confirmRecapModel = ""

	name := modelLabel(c.menu[c.selected])
	if previous != name {
		c.confirmRecapModel = name
		c.panelNotice = "Ctrl+R again: send excerpts from all chats to " + name + " for recaps (may cost money)"
	} else if err := c.cfg.SaveRecapModel(name); err != nil {
		c.panelNotice = "Could not save recap model: " + err.Error()
	} else {
		c.panelNotice = "Recap model · " + name
	}

	if !c.modelPanel() {
		return c.showNotice(c.panelNotice)
	}

	return nil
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

func (c *chat) modelPanel() bool {
	return c.modelMenu() && c.height >= 10 && c.width >= 42 && len(c.images) == 0
}

func (c *chat) modelLevel(alias string) string {
	if c.effortAlias == alias && c.effortValue != "" {
		return c.effortValue
	}

	if alias == c.agent.Session().Alias {
		return c.currentEffort()
	}

	if value := c.cfg.Models[alias].Reasoning; value != "" {
		return value
	}

	return "default"
}

// Cycle the active model's effort without consuming the draft. During a
// reply, the session writer owns the current settings until the turn ends.
func (c *chat) cycleDraftEffort() tea.Cmd {
	if c.agent.Session().Alias == "" || c.cancel != nil && c.operation != answering {
		return nil
	}

	levels, current := c.efforts(), c.currentEffort()
	if c.nextModel != nil {
		levels = effortLevels(c.nextModel.model)
		current = c.nextModel.model.Reasoning
	}

	if c.nextEffort != nil {
		current = *c.nextEffort
	}

	if len(levels) < 2 {
		return c.showNotice("No reasoning levels available")
	}

	label := levels[(max(0, slices.Index(levels, current))+1)%len(levels)]
	if c.cancel != nil {
		c.nextEffort = &label
		return c.showNotice("Next reasoning · " + label)
	}

	effort := label
	if effort == "default" {
		effort = ""
	}

	if err := c.agent.SetEffort(effort); err != nil {
		return c.showNotice("Reasoning not saved · " + singleLine(err.Error()))
	}

	return c.showNotice("Reasoning · " + label)
}

func (c *chat) cycleEffort(step int) {
	alias := strings.TrimPrefix(c.menu[c.selected].value, "/model ")
	levels := effortLevels(c.cfg.Models[alias])
	i := max(0, slices.Index(levels, c.modelLevel(alias)))
	c.effortAlias, c.effortValue = alias, levels[(i+step+len(levels))%len(levels)]
}

func modelPrices(m agent.Model) *agent.Prices {
	if m.Prices != nil {
		return m.Prices
	}

	return config.ReferencePrices(m)
}

// Only known rates. Subscription profiles show them as API equivalents so a
// list row never reads as a charge to the plan.
func modelPriceLabel(m agent.Model) string {
	prices := modelPrices(m)

	if prices == nil || prices.Input <= 0 || prices.Output <= 0 {
		return ""
	}

	label := fmt.Sprintf("$%g in · $%g out per 1M", prices.Input, prices.Output)
	if m.ChatGPT {
		label = "API equiv. " + label
	}

	return label
}

// Right side of a model row: known rates, then the active and default marks.
// A long ID truncates the left column, never the price.
func (c *chat) modelRate(alias string) string {
	rate := modelPriceLabel(c.cfg.Models[alias])
	if rate != "" {
		rate = terminal.Dim.Render(rate)
	}

	return strings.TrimSpace(rate + "  " + c.modelMarks(alias))
}

func (c *chat) modelMarks(alias string) string {
	marks := ""
	if alias == c.agent.Session().Alias {
		marks = "●"
	}

	if alias == c.cfg.Default {
		marks = strings.TrimSpace(marks + " ★")
	}

	if c.cfg.Recap.Enabled && alias == c.cfg.Recap.Model && (c.cfg.Recap.AllowOtherConnection || !c.agent.ActiveModel().ChatGPT && c.agent.SameConnection(c.cfg.Models[alias])) {
		marks = strings.TrimSpace(marks + " Recap")
	}

	for i, r := range routes(&c.cfg.Agents) {
		if r.Model == alias && alias != "" {
			marks = strings.TrimSpace(marks + " " + string("LMH"[i]))
		}
	}

	if marks == "" {
		return ""
	}

	return terminal.Marker.Render(marks)
}

func (c *chat) modelView() string {
	_, q, _ := strings.Cut(c.editor.Value(), " ")
	details := []string{"", "", ""}

	if len(c.menu) > 0 {
		alias := strings.TrimPrefix(c.menu[c.selected].value, "/model ")
		m := c.cfg.Models[alias]

		details[0] = singleLine(m.ID)
		if m.ChatGPT {
			details[0] += " · Subscription"
		} else if !m.NoAuth {
			details[0] += " · API"
		}

		window := m.ContextWindow
		if window == 0 {
			window, _ = config.ReferenceWindow(m)
		}

		if window > 0 {
			details[0] += " · Context " + terminal.TokenCount(window)
		}

		if prices := modelPrices(m); prices != nil && prices.Input > 0 && prices.Output > 0 {
			details[1] = fmt.Sprintf("API rates per 1M · $%g input · $%g output", prices.Input, prices.Output)
			if prices.Cached != nil {
				details[1] = fmt.Sprintf("API rates per 1M · $%g input · $%g cached · $%g output", prices.Input, *prices.Cached, prices.Output)
			}
		}

		levels := effortLevels(m)
		if i := slices.Index(levels, c.modelLevel(alias)); i >= 0 {
			levels[i] = "[" + levels[i] + "]"
		}

		details[2] = "Reasoning  " + singleLine(strings.Join(levels, "  "))
	}

	if c.panelNotice != "" {
		details[1] = c.panelNotice
	}

	// Size each provider independently so a long alias cannot push other groups off screen.
	inner, _ := panelSize(c.width, c.height-1)
	widths := make(map[string]int)

	for _, item := range c.menu {
		if item.detail == "" {
			continue
		}

		alias := modelLabel(item)

		provider := c.cfg.Models[alias].Provider
		if width := ansi.StringWidth(alias); width <= inner/2 {
			widths[provider] = max(widths[provider], width)
		}
	}

	title := "Select model · this chat"
	if c.importChatID != "" {
		title = "Select model · imported chat"
	}

	return c.choicePanel(title, q, "Ctrl+A Agents · Ctrl+R Recap · Ctrl+D Default · ←→ Reasoning · Enter Apply", details, func(item choice) string {
		alias := modelLabel(item)

		left := alias
		if item.detail != "" {
			padding := max(0, widths[c.cfg.Models[alias].Provider]-ansi.StringWidth(alias))
			left += strings.Repeat(" ", padding+2) + terminal.Dim.Render(item.detail)
		}

		return columns(left, c.modelRate(alias), inner-selectionWidth)
	})
}

func (c *chat) applyContextPolicy() {
	model := c.cfg.Models[c.agent.Session().Alias]
	c.agent.SetContextPolicy(c.cfg.ContextPolicy(model))
}
