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
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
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

func contextBar(used, limit, width int) string {
	if limit <= 0 || width <= 0 {
		return ""
	}

	filled := int(float64(min(max(used, 0), limit))/float64(limit)*float64(width) + 0.5)

	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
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

	used, estimated := c.agent.ContextSize()

	size := fmt.Sprintf("%d tokens", used)
	if estimated {
		size = "estimated " + size
	}

	lines := []string{"Last input · " + input, "Window · " + window, fmt.Sprintf("Context · %s · %s", c.contextLabel(), size)}
	if limit, _ := c.contextWindow(); limit > 0 && used > 0 {
		lines = append(lines, contextBar(used, limit, min(40, c.width))+fmt.Sprintf("  %d tokens left", max(0, limit-used)))
	}

	if sample := c.agent.Stats().Cache; sample.Input > 0 {
		lines = append(lines, fmt.Sprintf("Last cache sample · %d read + %d uncached = %d input", sample.Read, sample.Input-sample.Read, sample.Input))
	}

	model := c.cfg.Models[c.agent.Session().Alias]
	if p := c.cfg.ContextPolicy(model); p.StandardLimit > 0 {
		tier := "Standard"
		if n > p.StandardLimit {
			tier = "Extended"
		} else if n == 0 {
			tier = "unknown"
		}

		lines = append(lines, fmt.Sprintf("Extended context · %s · standard through %d input tokens · last input: %s", onOff(p.AllowsExtended()), p.StandardLimit, tier))
		if rates := config.ReferencePrices(model); model.Prices == nil && rates != nil && rates.Long != nil {
			lines = append(lines, "API equivalent · USD per 1M · uncached / cached / output", fmt.Sprintf("Standard  $%g / $%g / $%g", rates.Input, *rates.Cached, rates.Output), fmt.Sprintf("Extended  $%g / $%g / $%g", rates.Long.Input, *rates.Long.Cached, rates.Long.Output))
		}
	}

	s := c.agent.ContextStats()

	lines = append(lines, "", "Current history · bytes, not tokens")

	total := s.Instructions + s.User + s.Assistant + s.Calls + s.Tools + s.Reasoning + s.Images
	for _, part := range []struct {
		name  string
		size  int
		extra string
	}{
		{"Instructions", s.Instructions, ""},
		{"User text", s.User, fmt.Sprintf(" · %d prompts", s.Prompts)},
		{"Assistant text", s.Assistant, ""},
		{"Tool arguments", s.Calls, ""},
		{"Tool results", s.Tools, fmt.Sprintf(" · %d results", s.Results)},
		{"Reasoning items", s.Reasoning, ""},
		{"Images", s.Images, fmt.Sprintf(" encoded · %d attached", s.Attachments)},
	} {
		if part.size == 0 {
			continue
		}

		lines = append(lines, fmt.Sprintf("%-16s %s  %s%s", part.name, contextBar(part.size, total, 12), contextBytes(part.size), part.extra))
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

	lines = append(lines, "Context budget · "+mode, "When full · "+c.cfg.Context.FillAction())

	if s.Summarized > 0 {
		lines = append(lines, fmt.Sprintf("Summary · %d earlier journal entries · /context restore to undo", s.Summarized))
	}

	if s.ArchivedReplies+s.ArchivedTools+s.ArchivedImages > 0 {
		lines = append(lines, fmt.Sprintf("Checkpoint · %d results (%d stale reads) · %d images · %d replies shortened", s.ArchivedTools, s.Stale, s.ArchivedImages, s.ArchivedReplies))
	}

	if s.Repeats > 0 {
		lines = append(lines, fmt.Sprintf("Omitted · %s across %d exact repeats", contextBytes(s.SavedBytes), s.Repeats))
	}

	if s.FileDiffs > 0 {
		lines = append(lines, fmt.Sprintf("Omitted · %s across %d file diffs", contextBytes(s.DiffBytes), s.FileDiffs))
	}

	if s.Largest[0].Bytes > 0 {
		lines = append(lines, "", "Largest projected entries · bytes")
	}

	for _, entry := range s.Largest {
		if entry.Bytes > 0 {
			lines = append(lines, fmt.Sprintf("Projected #%d · %s · %s", entry.Index, singleLine(entry.Role), contextBytes(entry.Bytes)))
		}
	}

	return strings.Join(lines, "\n")
}

func (c *chat) contextCommand(arg string) {
	var err error

	switch arg {
	case "":
		c.add(c.contextReport())
		return
	case "summary":
		if text := c.agent.ContextSummary(); text != "" {
			c.message("·", "Context summary\n"+text)
		} else {
			c.add("No saved context summary")
		}

		return
	case "archive":
		var saved int

		before := c.agent.ArchivedCount()

		saved, err = c.agent.Compact(true)
		if err == nil {
			if c.agent.ArchivedCount() == before {
				c.add("Nothing eligible to archive")
			} else if saved == 0 {
				c.add("Reasoning archived · token savings unknown · /context restore to undo")
			} else {
				c.add(fmt.Sprintf("Context archived · ~%d tokens removed · /context restore to undo", saved))
			}

			return
		}
	case "restore":
		err = c.agent.RestoreContext()
	case "auto":
		err = c.agent.ResumeCompaction()
	default:
		c.add("Usage: /context [compact|summary|archive|restore|auto]")
		return
	}

	if err != nil {
		c.add("! " + err.Error())
		return
	}

	c.add(c.contextReport())
}

type summaryResult struct {
	before int
	usage  agent.Usage
	err    error
}

func (c *chat) startSummary(focus string) tea.Cmd {
	a := c.agent
	if !a.Session().HasTurns() {
		c.add("No older turns to summarize")
		return nil
	}

	before, _ := a.ContextSize()

	return tea.Batch(pulse(), c.begin(compacting, func(ctx context.Context) tea.Msg {
		usage, err := a.Summarize(ctx, focus)
		return summaryResult{before, usage, err}
	}))
}
