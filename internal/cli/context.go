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

	"github.com/danilrwx/toki/internal/agent"
)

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

	if s.FileDiffs > 0 {
		lines = append(lines, fmt.Sprintf("Omitted · %s across %d file diffs", contextBytes(s.DiffBytes), s.FileDiffs))
	}

	return strings.Join(lines, "\n")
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

func compactionLabel(event agent.Compaction) string {
	if event.Before == event.After {
		return "Reasoning archived · token savings unknown"
	}

	return fmt.Sprintf("Context compacted · ~%s → ~%s · %d items archived", tokenCount(event.Before), tokenCount(event.After), event.Items)
}
