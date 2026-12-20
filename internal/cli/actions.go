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
	"strings"
	"time"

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

		cost := "—"
		if u.CostKnown {
			cost = fmt.Sprintf("$%.6f", u.Cost)
		}

		label := "Estimated API cost"
		if u.ReferenceCost {
			label = "Estimated API-equivalent cost (reference rates)"
		}

		lines = append(lines, cache, label+" "+cost)
	}

	if len(lines) == 0 {
		return "No usage reported yet"
	}

	return strings.Join(lines, "\n")
}

// Cross-provider choices always start a clean session. Never silently send
// existing history, pasted data or a pending draft to a different endpoint.
func (c *chat) switchModel(alias string, m agent.Model) error {
	if c.agent.SameConnection(m) {
		if err := c.agent.SwitchModel(alias, m); err != nil {
			return err
		}

		c.cfg.configureContext(c.agent)

		return nil
	}

	if m.Provider == "" {
		return fmt.Errorf("different endpoint · start tk --model %s", alias)
	}

	if c.editor.Value() != "" || len(c.startupSkills) != 0 || c.pasting || len(c.images) != 0 || c.agent.Session().HasTurns() && !c.agent.Session().Saved() {
		return fmt.Errorf("cannot move pending work or startup skills to another provider · start tk --model %s", alias)
	}

	next, err := c.agent.Session().NewChat()
	if err != nil {
		return err
	}

	a, err := c.startAgent(next, m, alias, nil)
	if err != nil {
		next.Close()
		return err
	}

	c.open(a)

	return nil
}

// A transition replaces all chat-local UI state, but retains terminal settings.
func (c *chat) open(a *agent.Agent) {
	c.agent.Session().Close()
	c.agent = a
	c.stopLimits()
	c.codexLimits = agent.Limits{}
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

	if s.ArchivedTools+s.ArchivedImages > 0 {
		lines = append(lines, fmt.Sprintf("Checkpoint · %d results (%d stale reads) · %d images archived", s.ArchivedTools, s.Stale, s.ArchivedImages))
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

	if fallback := formatLimits(c.codexLimits, now, limitCompact); fallback != "" {
		return "Codex · " + fallback
	}

	return ""
}

func formatLimits(limits agent.Limits, now time.Time, style limitStyle) string {
	var parts []string

	for _, item := range []struct {
		name  string
		quota agent.Quota
	}{{"5h", limits.FiveHour}, {"7d", limits.Weekly}} {
		q := item.quota
		if q.Seen.IsZero() || !q.Reset.IsZero() && !now.Before(q.Reset) || q.Reset.IsZero() && now.Sub(q.Seen) > 15*time.Minute {
			continue
		}

		pct := fmt.Sprintf("%.0f%%", q.Remaining)
		if q.Remaining > 0 && q.Remaining < 1 {
			pct = "<1%"
		}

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

		saved, err = c.agent.Compact(true)
		if err == nil {
			if saved == 0 {
				c.add("Nothing eligible to archive")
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
