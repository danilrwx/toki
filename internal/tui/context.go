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
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/terminal"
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

	pct := 100 * float64(used) / float64(limit)

	return meter(pct, width, pressureColor(pct))
}

type contextOverview struct {
	used, limit                               int
	label, size                               string
	summary, history, largest, details, rates []string
}

func (r contextOverview) rows(width int) []string {
	label := ink(blue, r.label)
	if r.limit > 0 {
		label = ink(pressureColor(100*float64(r.used)/float64(r.limit)), r.label)
	}

	top := terminal.Accent.Render("Context") + "  " + label + "  ·  " + r.size
	lines := []string{top}

	if r.limit > 0 && r.used > 0 {
		left := fmt.Sprintf("%d tokens left", max(0, r.limit-r.used))
		if w := min(30, width-len(left)-2); w >= 6 {
			left = contextBar(r.used, r.limit, w) + "  " + left
		}

		lines = append(lines, left)
	}

	lines = append(lines, r.summary...)
	lines = append(lines, "")

	split := width - 31

	paired := width >= 84 && len(r.largest) > 0
	for _, line := range r.history {
		paired = paired && ansi.StringWidth(line) < split
	}

	for _, line := range r.largest {
		paired = paired && ansi.StringWidth(line) <= 28
	}

	if paired {
		for i := 0; i < max(len(r.history), len(r.largest)); i++ {
			var row string
			if i < len(r.history) {
				row = r.history[i]
			}

			row += strings.Repeat(" ", split-ansi.StringWidth(row)) + terminal.Dim.Render("│  ")
			if i < len(r.largest) {
				row += r.largest[i]
			}

			lines = append(lines, row)
		}
	} else {
		lines = append(lines, r.history...)
		if len(r.largest) > 0 {
			lines = append(lines, "")
			lines = append(lines, r.largest...)
		}
	}

	lines = append(lines, "", terminal.Accent.Render("Context management"))

	lines = append(lines, r.details...)
	if len(r.rates) > 0 {
		lines = append(lines, "")
		lines = append(lines, r.rates...)
	}

	return lines
}

func (c *chat) contextReport() string {
	return ansi.Strip(strings.Join(c.contextOverview().rows(c.width), "\n"))
}

func (c *chat) contextOverview() contextOverview {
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

	limit, _ := c.contextWindow()

	r := contextOverview{used: used, limit: limit, label: c.contextLabel(), size: size, summary: []string{terminal.Dim.Render("Last input · ") + input, terminal.Dim.Render("Window · ") + window}}
	if sample := c.agent.Stats().Cache; sample.Input > 0 {
		r.summary = append(r.summary, terminal.Dim.Render("Last cache sample · ")+ink(green, fmt.Sprintf("%d read", sample.Read))+fmt.Sprintf(" + %d uncached = %d input", sample.Input-sample.Read, sample.Input))
	}

	model := c.cfg.Models[c.agent.Session().Alias]
	if p := c.cfg.ContextPolicy(model); p.StandardLimit > 0 {
		tier := "Standard"
		if n > p.StandardLimit {
			tier = "Extended"
		} else if n == 0 {
			tier = "unknown"
		}

		r.rates = append(r.rates, terminal.Accent.Render("Extended context")+fmt.Sprintf(" · %s · standard through %d input tokens · last input: %s", onOff(p.AllowsExtended()), p.StandardLimit, tier))
		if rates := config.ReferencePrices(model); model.Prices == nil && rates != nil && rates.Long != nil {
			r.rates = append(r.rates, terminal.Dim.Render("API equivalent · USD per 1M · uncached / cached / output"), terminal.Dim.Render("Standard  ")+ink(gold, fmt.Sprintf("$%g / $%g / $%g", rates.Input, *rates.Cached, rates.Output)), terminal.Dim.Render("Extended  ")+ink(gold, fmt.Sprintf("$%g / $%g / $%g", rates.Long.Input, *rates.Long.Cached, rates.Long.Output)))
		}
	}

	s := c.agent.ContextStats()

	r.history = []string{terminal.Accent.Render("Current history") + terminal.Dim.Render(" · bytes, not tokens")}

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

		r.history = append(r.history, fmt.Sprintf("%s %s  %s%s", terminal.Dim.Render(fmt.Sprintf("%-15s", part.name)), meter(100*float64(part.size)/float64(max(1, total)), 12, blue), contextBytes(part.size), terminal.Dim.Render(part.extra)))
	}

	if s.Attachments+s.ArchivedImages > 0 {
		r.summary = append(r.summary, fmt.Sprintf("Images · %d active (~%d tokens) · %d archived · /context images", s.Attachments, s.ImageTokens, s.ArchivedImages))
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

	lines := []string{terminal.Dim.Render("Budget     ") + mode, terminal.Dim.Render("When full  ") + c.cfg.Context.FillAction()}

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
		r.largest = []string{terminal.Accent.Render("Largest projected entries")}
	}

	for _, entry := range s.Largest {
		if entry.Bytes > 0 {
			r.largest = append(r.largest, fmt.Sprintf("#%-5d %-10s %9s", entry.Index, singleLine(entry.Role), contextBytes(entry.Bytes)))
		}
	}

	r.details = lines

	return r
}

func (c *chat) listScreenshots() {
	shots := c.agent.Screenshots()
	if len(shots) == 0 {
		c.add("No user screenshots in this chat")
		return
	}

	var lines []string

	for _, shot := range shots {
		state := "active"
		if shot.Archived {
			state = "archived"
		}

		line := fmt.Sprintf("#%d · %s", shot.ID, state)
		if shot.Width > 0 {
			line += fmt.Sprintf(" · %d×%d", shot.Width, shot.Height)
		}

		if shot.Width != shot.SendWidth || shot.Height != shot.SendHeight {
			line += fmt.Sprintf(" → %d×%d", shot.SendWidth, shot.SendHeight)
		}

		lines = append(lines, line)
	}

	c.add("User screenshots · /context image N to attach one to your draft\n" + strings.Join(lines, "\n"))
}

func (c *chat) contextCommand(arg string) {
	if raw, ok := strings.CutPrefix(arg, "image "); ok {
		id, _ := strconv.Atoi(strings.TrimSpace(raw))

		url, found := c.agent.Screenshot(id)
		if !found {
			c.add("! Unknown screenshot · /context images")
			return
		}

		if len(c.images) >= maxImages {
			c.add("Up to 4 images per message")
			return
		}

		c.images = append(c.images, url)

		return
	}

	var err error

	switch arg {
	case "":
		c.add(c.contextReport())
		return
	case "images":
		c.listScreenshots()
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
		c.add("Usage: /context [compact|summary|archive|restore|auto|images|image N]")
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

	return c.begin(compacting, func(ctx context.Context) tea.Msg {
		usage, err := a.Summarize(ctx, focus)
		return summaryResult{before, usage, err}
	})
}
