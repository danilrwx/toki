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
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/agent"

	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/terminal"
	"github.com/danilrwx/toki/internal/theme"
)

type transcript struct {
	appearance       theme.Appearance
	palette          *theme.Palette
	codeBackground   *theme.Palette
	promptBackground *theme.Palette
	preview          string
	lineClick        lineClick
	flash            *lineFlash
	content          string
	buttons          map[int]terminal.Button
	cleared          int
	padding          int
	view             viewport.Model
	drag             *selection
	thread           []entry
	expanded         bool
	toolDetails      bool
	noColor          bool
}

func (c *transcript) add(text string) {
	if msg, ok := strings.CutPrefix(text, "! "); ok {
		c.message("!", msg)
		return
	}

	c.message("·", text)
}

func replyEntry(reply agent.ReplyStats) entry {
	return entry{prefix: "stats", reply: &reply, text: ansi.Strip(replyStatsLabel(reply))}
}

func (c *transcript) appendReply(text string) {
	text = strings.Map(terminal.Clean, text)
	if strings.TrimSpace(text) != "" {
		c.thread = append(c.thread, entry{text: text})
	}
}

func (c *transcript) message(prefix, text string) {
	c.thread = append(c.thread, entry{prefix: prefix, text: strings.Map(terminal.Clean, text)})
	c.reflow()
}

// Blank rows below the last message let the viewport scroll all the way
// to the prompt. They belong to scrollback geometry, not the editor layout.
func (c *transcript) visibleRows() int {
	if len(c.thread) == 0 {
		return 0
	}

	return min(c.view.Height, max(0, c.view.TotalLineCount()-c.padding-c.view.YOffset))
}

func (c *transcript) toggleBash() {
	switch {
	case !c.expanded:
		c.expanded = true
		c.toolDetails = false
	case !c.toolDetails:
		c.toolDetails = true
	default:
		c.expanded = false
		c.toolDetails = false
	}

	c.reflow()
}

func (c *transcript) layoutReply(item *entry, row int) string {
	if item.columns != c.view.Width {
		a := c.appearance
		a.DisableHyperlinks = a.DisableHyperlinks || c.noColor

		box := terminal.NewSurface(a.Reply, c.view.Width, c.palette, a.ReplyBackground, "")
		if a.Reply.X == nil && !a.ReplyBackground {
			box.Left = min(2, max(0, box.Inner()-2))
			if a.Code.Rules != "" {
				box.Left = 0
			}
		}

		text, buttons := terminal.LayoutStyledReply(item.text, box.Inner(), c.palette, c.codeBackground != nil, a)

		lines := strings.Split(text, "\n")
		for i := range lines {
			lines[i] = box.Prefix(i) + lines[i]
		}

		item.rendered = box.Frame(lines)

		item.buttons = buttons
		for i := range item.buttons {
			b := &item.buttons[i]

			b.Row += box.Pad
			if box.Top {
				b.Row++
			}

			offset := box.Left + ansi.StringWidth(box.Marker)
			b.Start += offset
			b.End += offset
		}

		item.columns = c.view.Width
	}

	for _, button := range item.buttons {
		button.Row += row
		c.buttons[button.Row] = button
	}

	return item.rendered
}

func messageSurface(b theme.Block, width int, p *theme.Palette, shade bool) terminal.Surface {
	marker := "┃"
	if shade {
		marker = "›"
	}

	return terminal.NewSurface(b, width, p, shade, marker)
}

func (c *transcript) userBlock(text string) string {
	b := c.appearance.User
	shade := c.promptBackground != nil && c.view.Width >= 8
	box := messageSurface(b, c.view.Width, c.palette, shade)

	lines := strings.Split(ansi.Hardwrap(terminal.ExpandTabs(text), box.Inner(), true), "\n")
	if !shade && b.Bold == "" {
		lines[0] = terminal.Accent.Render(lines[0])
	}

	for i := range lines {
		lines[i] = box.Prefix(i) + lines[i]
	}

	return box.Frame(lines)
}

func (c *transcript) reflow() {
	thread := c.thread

	blocks := make([]string, 0, len(thread))
	c.buttons = make(map[int]terminal.Button)
	row := 0

	clearedBlocks := 0

	for i := 0; i < len(thread); i++ {
		if i < c.cleared {
			clearedBlocks = len(blocks) + 1
		}

		item := &thread[i]
		item.row = row

		if len(item.calls) > 0 {
			end := i + 1
			for end < len(thread) && end != c.cleared && len(thread[end].calls) > 0 {
				end++
			}

			block := toolBlock(thread[i:end], c.view.Width, c.expanded, c.toolDetails, c.noColor, c.appearance)
			i = end - 1

			blocks = append(blocks, block)
			row += strings.Count(block, "\n") + 2

			continue
		}

		prefix, text := item.prefix, item.text

		indent := "  "

		switch prefix {
		case "", inputPrompt:
			var block string
			if prefix == "" {
				block = c.layoutReply(item, row)
			} else {
				block = c.userBlock(text)
			}

			blocks = append(blocks, block)
			row += strings.Count(block, "\n") + 2

			continue
		case "stats":
			if item.reply != nil {
				item.rendered = styledStats(*item.reply, c.appearance)
				if item.rendered == "" {
					continue
				}

				text = item.rendered
			}
		case "!":
			indent = terminal.Warning.Render("!") + " "
		case "•", "·":
			indent = terminal.Dim.Render(prefix) + " "
		}

		text = ansi.Hardwrap(terminal.ExpandTabs(text), max(1, c.view.Width-2), true)

		text = strings.ReplaceAll(text, "\n", "\n  ")
		if prefix == "•" || prefix == "·" || prefix == "stats" && item.rendered == "" {
			text = terminal.Dim.Render(text)
		}

		blocks = append(blocks, indent+text)
		row += strings.Count(text, "\n") + 2
	}

	if strings.TrimSpace(c.preview) != "" {
		// Render the current snapshot without committing it to the transcript.
		text := c.layoutReply(&entry{text: strings.Map(terminal.Clean, c.preview)}, row)
		blocks = append(blocks, text)
	}

	follow := c.view.AtBottom()
	content := strings.Join(blocks, "\n\n")

	c.content = content

	c.padding = 0
	if c.cleared > 0 && !c.expanded {
		tail := 0
		for i := clearedBlocks; i < len(blocks) && tail < c.view.Height; i++ {
			if i > clearedBlocks {
				tail++
			}

			tail += 1 + strings.Count(blocks[i], "\n")
		}

		c.padding = max(0, c.view.Height-tail)
		content += strings.Repeat("\n", c.padding)
	}

	c.view.SetContent(content)

	c.view.SetYOffset(c.view.YOffset)

	if follow {
		c.view.GotoBottom()
	}
}

func (c *transcript) recordCommand(line string) {
	c.recordTool(line, false)
}

func (c *transcript) recordTool(line string, mcp bool) {
	n := len(c.thread)
	if mcp || n == c.cleared || c.thread[n-1].calls == nil || c.thread[n-1].mcp {
		c.thread = append(c.thread, entry{mcp: mcp})
	}

	last := &c.thread[len(c.thread)-1]
	last.calls = append(last.calls, strings.Map(terminal.Clean, line))
}

func safeToolArguments(raw string) string {
	if raw == "" {
		return ""
	}

	if agent.PossibleSecret(raw) {
		return "Possible secret · arguments hidden"
	}

	var buf bytes.Buffer
	if json.Indent(&buf, []byte(raw), "", "  ") == nil {
		raw = buf.String()
	}

	return strings.Map(terminal.Clean, raw)
}

type toolSummary struct {
	done    int
	elapsed time.Duration
	failed  bool
}

func (c *transcript) finishTool(done agent.ToolFinished) {
	i := len(c.thread) - 1
	for i >= 0 && len(c.thread[i].calls) == 0 {
		i--
	}

	if i < 0 {
		return
	}

	item := &c.thread[i]
	if item.tools.done >= len(item.calls) {
		return
	}

	item.finished = append(item.finished, done)
	item.tools.done++
	item.tools.elapsed += done.Elapsed
	item.tools.failed = item.tools.failed || !done.Success
}

func (s toolSummary) line(label string, count, width int, a theme.Appearance) string {
	if s.done != count {
		if a.Emoji {
			return ansi.Truncate("⏳ "+label, width, "…")
		}

		return ansi.Truncate("• "+label, width, "…")
	}

	return toolLine(label, !s.failed, s.elapsed, width, a)
}

// Keep the full names for search and expansion. Only collapse adjacent calls.
func toolBlock(entries []entry, width int, expanded, details, noColor bool, a theme.Appearance) string {
	var lines []string

	row := entries[0].row
	for len(entries) > 0 {
		item := &entries[0]
		item.row = row
		entries = entries[1:]

		if !item.mcp {
			if details {
				for len(item.formatted) < len(item.calls) {
					item.formatted = append(item.formatted, shellView{})
				}

				for i, call := range item.calls {
					if i > 0 {
						lines = append(lines, "")
						row++
					}

					label := toolName("Bash")
					if len(item.calls) > 1 {
						label += terminal.Dim.Render(fmt.Sprintf("  %d/%d", i+1, len(item.calls)))
					}

					text, changed := item.formatted[i].render(call, width, noColor, a)
					if changed {
						label += terminal.Dim.Render(" · layout")
					}

					status := toolSummary{}

					if i < len(item.finished) {
						done := item.finished[i]
						status = toolSummary{done: 1, elapsed: done.Elapsed, failed: !done.Success}
					} else if len(item.calls) == 1 {
						status = item.tools
					}

					lines = append(lines, status.line(label, 1, width, a))
					row++

					lines = append(lines, text)
					row += 1 + strings.Count(text, "\n")
				}

				continue
			}

			text := toolName("Bash") + terminal.Dim.Render(fmt.Sprintf("  ×%d", len(item.calls)))
			if !expanded {
				quoted := make([]string, len(item.calls))
				for i, call := range item.calls {
					quoted[i] = "$ " + strconv.Quote(strings.TrimPrefix(call, "$ "))
				}

				text += terminal.Dim.Render(terminal.BashSummary(quoted))
			}

			lines = append(lines, item.tools.line(terminal.ExpandTabs(text), len(item.calls), width, a))
			row++

			if expanded {
				summaries := make([]string, 0, len(item.calls))
				for _, call := range item.calls {
					first, _, multiline := strings.Cut(call, "\n")
					if multiline {
						first += fmt.Sprintf(" · %d lines", 1+strings.Count(call, "\n"))
					}

					summaries = append(summaries, ansi.Truncate(singleLine(first), max(1, width-2), "…"))
				}

				commands := strings.Join(summaries, "\n")
				text := "  " + strings.ReplaceAll(commands, "\n", "\n  ")
				text = terminal.Dim.Render(text)
				lines = append(lines, text)
				row += 1 + strings.Count(commands, "\n")
			}

			continue
		}

		name := item.calls[0]
		if expanded {
			if !details && item.tools.done == 1 && ansi.StringWidth(name)+12 <= width {
				lines = append(lines, item.tools.line(terminal.Dim.Render(name), 1, width, a))
				row++

				continue
			}

			line := ansi.Hardwrap(name, max(1, width-2), true)

			row += 1 + strings.Count(line, "\n")
			if details && item.tools.done == 1 && ansi.StringWidth(name)+12 <= width {
				lines = append(lines, item.tools.line(terminal.Dim.Render(name), 1, width, a))
			} else {
				lines = append(lines, terminal.Dim.Render("• "+strings.ReplaceAll(line, "\n", "\n  ")))
			}

			if details && item.arguments != "" {
				args := item.arguments
				if !noColor && !a.Monochrome && !a.PlainTools {
					args = terminal.HighlightCode("json", args)
				}

				args = ansi.Hardwrap(terminal.ExpandTabs(args), max(1, width-2), true)
				lines = append(lines, "  "+strings.ReplaceAll(args, "\n", "\n  "))
				row += 1 + strings.Count(args, "\n")
			}

			continue
		}

		count := 1
		summary := item.tools

		for len(entries) > 0 && entries[0].mcp && entries[0].calls[0] == name {
			entries[0].row = row
			summary.done += entries[0].tools.done
			summary.elapsed += entries[0].tools.elapsed
			summary.failed = summary.failed || entries[0].tools.failed
			count++
			entries = entries[1:]
		}

		row++

		server, tool := "MCP", name
		if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
			if id, action, found := strings.Cut(rest, "__"); found && id != "" && action != "" && !strings.Contains(action, "__") {
				server, tool = strings.ToUpper(id[:1])+id[1:], action
			}
		}

		suffix := ""
		if count > 1 {
			suffix = fmt.Sprintf(" ×%d", count)
		}

		label := toolName(fmt.Sprintf("%-4s", server)) + "  " + terminal.Dim.Render(tool)
		label = ansi.Truncate(label, max(0, width-2-ansi.StringWidth(suffix)), "…")
		lines = append(lines, summary.line(label+terminal.Dim.Render(suffix), count, width, a))
	}

	return strings.Join(lines, "\n")
}

func (c *transcript) jumpPrompt(next bool) {
	row := -1

	for _, item := range c.thread {
		if item.prefix != inputPrompt {
			continue
		}

		if item.row >= c.view.YOffset {
			if next && item.row > c.view.YOffset {
				row = item.row
				break
			}

			if !next {
				break
			}
		} else if !next {
			row = item.row
		}
	}

	if row >= 0 {
		c.view.SetYOffset(row)
	} else if next {
		c.view.GotoBottom()
	}
}
