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
	"net/url"
	"strings"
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

func (c *chat) branch(fork bool) error {
	var instructions string

	if !fork {
		text, err := c.workspace.Startup(c.startupSkills)
		if err != nil {
			return err
		}

		instructions = text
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

		if u.CacheWrite > 0 {
			cache += fmt.Sprintf(" · cache write %d", u.CacheWrite)
		}

		cost := "—"
		if u.CostKnown {
			cost = fmt.Sprintf("$%.6f", u.Cost)
		}

		label := "Estimated API cost"
		if u.ReferenceCost {
			label = "Estimated API-equivalent cost (reference rates)"
		}

		lines = append(lines, cache, label+" "+cost)
		if u.Standard.Requests+u.Extended.Requests > 0 {
			lines = append(lines, "Standard · "+tierCell(u.Standard)+" · Extended · "+tierCell(u.Extended))
		}
	}

	if len(lines) == 0 {
		return "No usage reported yet"
	}

	return strings.Join(lines, "\n")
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

// A transition replaces all chat-local UI state, but retains terminal settings.
func (c *chat) open(a *agent.Agent) {
	c.agent.Session().Close()
	c.agent = a
	c.confirmModel, c.nextModel = nil, nil
	c.resumeQueue = false
	c.stopLimits()
	c.codexLimits = agent.Limits{}
	c.cfg.configureAgent(a)
	c.transcript = transcript{view: c.view, expanded: c.cfg.UI.ShowBash}
	c.view.SetContent("")
	c.view.GotoTop()
	c.inputState = inputState{editor: c.editor}
	c.sessions = nil
	c.warned = time.Time{}
	c.queue, c.queuePicker, c.queueDraft = nil, nil, nil
	c.steer.drain()
	c.steer.deliveredInputs()
	c.setInput("")
	c.showHistory()
}

func contextBytes(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}

	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}

	return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
}

func (c *chat) contextReport() string {
	n := c.agent.LastInput()

	input := "unknown"
	if n > 0 {
		input = fmt.Sprintf("%d tokens", n)
	}

	window := "unknown"
	if limit, source := c.contextWindow(); limit > 0 {
		window = fmt.Sprintf("%d tokens · %s", limit, source)
		if n > limit {
			window += " · smaller than reported input"
		}
	}

	used, _ := c.agent.ContextSize()

	lines := []string{"Last input · " + input, "Window · " + window, fmt.Sprintf("Context · %s · %d tokens", c.contextLabel(), used)}
	if sample := c.agent.Stats().Cache; sample.Input > 0 {
		lines = append(lines, fmt.Sprintf("Last cache sample · %d read + %d uncached = %d input", sample.Read, sample.Input-sample.Read, sample.Input))
	}

	model := c.cfg.Models[c.agent.Session().Alias]
	if p := c.cfg.contextPolicy(model); p.StandardLimit > 0 {
		tier := "Standard"
		if n > p.StandardLimit {
			tier = "Extended"
		} else if n == 0 {
			tier = "unknown"
		}

		lines = append(lines, fmt.Sprintf("Extended context · %s · standard through %d input tokens · last input: %s", onOff(p.AllowsExtended()), p.StandardLimit, tier))
		if rates := referencePrices(model); model.Prices == nil && rates != nil && rates.Long != nil {
			lines = append(lines, "API equivalent · USD per 1M · uncached / cached / output", fmt.Sprintf("Standard  $%g / $%g / $%g", rates.Input, *rates.Cached, rates.Output), fmt.Sprintf("Extended  $%g / $%g / $%g", rates.Long.Input, *rates.Long.Cached, rates.Long.Output))
		}
	}

	s := c.agent.ContextStats()

	lines = append(lines, "", "Current history · bytes, not tokens", "Instructions · "+contextBytes(s.Instructions), fmt.Sprintf("User text · %s · %d prompts", contextBytes(s.User), s.Prompts), "Assistant text · "+contextBytes(s.Assistant), "Tool arguments · "+contextBytes(s.Calls), fmt.Sprintf("Tool results · %s · %d results", contextBytes(s.Tools), s.Results))
	if s.Reasoning > 0 {
		lines = append(lines, "Reasoning items · "+contextBytes(s.Reasoning))
	}

	if s.Attachments > 0 {
		lines = append(lines, fmt.Sprintf("Images · %s encoded · %d attached", contextBytes(s.Images), s.Attachments))
	}

	mode := agent.Budget(s.Budget).String()
	if s.Budget > 0 {
		mode += " tokens"
	} else if s.Budget == 0 {
		if limit, _ := c.contextWindow(); limit == 0 {
			mode += " · unknown window, on overflow only"
		} else {
			mode += " · 70% / 85% / 95%"
		}
	}

	if s.Paused {
		mode += " · paused"
	}

	lines = append(lines, "Context budget · "+mode)

	if s.ArchivedReplies+s.ArchivedTools+s.ArchivedImages > 0 {
		lines = append(lines, fmt.Sprintf("Checkpoint · %d results (%d stale reads) · %d images · %d replies shortened", s.ArchivedTools, s.Stale, s.ArchivedImages, s.ArchivedReplies))
	}

	if s.Repeats > 0 {
		lines = append(lines, fmt.Sprintf("Omitted · %s across %d exact repeats", contextBytes(s.SavedBytes), s.Repeats))
	}

	return strings.Join(lines, "\n")
}

type limitStyle int

const (
	limitCompact limitStyle = iota
	limitDetail
)

func (c *chat) limitLabel(now time.Time) string {
	if !c.cfg.Models[c.agent.Session().Alias].ChatGPT {
		return ""
	}

	if native := formatLimits(c.agent.Limits(), now, limitCompact); native != "" {
		return native
	}

	return formatLimits(c.codexLimits, now, limitCompact)
}

type quotaWindow struct {
	name  string
	quota agent.Quota
}

func quotaWindows(limits agent.Limits, now time.Time) []quotaWindow {
	var windows []quotaWindow

	for _, item := range []quotaWindow{{"5h", limits.FiveHour}, {"7d", limits.Weekly}} {
		q := item.quota
		if q.Seen.IsZero() || !q.Reset.IsZero() && !now.Before(q.Reset) || q.Reset.IsZero() && now.Sub(q.Seen) > 15*time.Minute {
			continue
		}

		windows = append(windows, item)
	}

	return windows
}

func remainingPercent(q agent.Quota) string {
	if q.Remaining > 0 && q.Remaining < 1 {
		return "<1%"
	}

	return fmt.Sprintf("%.0f%%", q.Remaining)
}

func formatLimits(limits agent.Limits, now time.Time, style limitStyle) string {
	var parts []string

	for _, item := range quotaWindows(limits, now) {
		q := item.quota
		pct := remainingPercent(q)

		text := item.name + " " + pct
		if style == limitDetail {
			text += " left"
			if !q.Reset.IsZero() {
				text += " · resets " + q.Reset.Local().Format("02 Jan 15:04 MST")
			}

			text += " · as of " + q.Seen.Local().Format("15:04")
		}

		parts = append(parts, text)
	}

	if len(parts) == 0 {
		return ""
	}

	if style == limitDetail {
		return "Subscription\n" + strings.Join(parts, "\n")
	}

	return strings.Join(parts, " · ") + " left"
}

func (c *chat) contextCommand(arg string) {
	var err error

	switch arg {
	case "":
		c.add(c.contextReport())
		return
	case "compact":
		var saved int

		before := c.agent.ArchivedCount()

		saved, err = c.agent.Compact(true)
		if err == nil {
			if c.agent.ArchivedCount() == before {
				c.add("Nothing eligible to archive")
			} else if saved == 0 {
				c.add("Reasoning archived · token savings unknown · /context restore to undo")
			} else {
				c.add(fmt.Sprintf("Context checkpoint · ~%d tokens removed · /context restore to undo", saved))
			}

			return
		}
	case "restore":
		err = c.agent.RestoreContext()
	case "auto":
		err = c.agent.ResumeCompaction()
	default:
		c.add("Usage: /context [compact|restore|auto]")
		return
	}

	if err != nil {
		c.add("! " + err.Error())
		return
	}

	c.add(c.contextReport())
}
