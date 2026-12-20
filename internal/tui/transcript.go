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
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/terminal"
)

type transcript struct {
	preview   string
	lineClick lineClick
	flash     *lineFlash
	content   string
	buttons   map[int]terminal.Button
	cleared   int
	padding   int
	view      viewport.Model
	drag      *selection
	thread    []entry
	expanded  bool
}

func (c *transcript) add(text string) {
	if msg, ok := strings.CutPrefix(text, "! "); ok {
		c.message("!", msg)
		return
	}

	c.message("·", text)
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
	c.expanded = !c.expanded
	c.reflow()
}

func (c *transcript) reflow() {
	thread := c.thread

	blocks := make([]string, 0, len(thread))
	c.buttons = make(map[int]terminal.Button)
	row := 0

	for i := range thread {
		item := &thread[i]
		item.row = row

		if item.mcp {
			block := mcpBlock(item.calls, c.view.Width, c.expanded)
			blocks = append(blocks, block)
			row += strings.Count(block, "\n") + 2

			continue
		}

		prefix, text := item.prefix, item.text
		if len(item.calls) > 0 {
			prefix = "•"

			text = fmt.Sprintf("Tool ×%d", len(item.calls))
			if c.expanded {
				text += "\n" + strings.Join(item.calls, "\n")
			} else {
				text = ansi.Truncate(terminal.ExpandTabs(text+terminal.BashSummary(item.calls)), max(1, c.view.Width-2), "…")
			}
		}

		indent := "  "

		switch prefix {
		case "":
			if item.columns != c.view.Width {
				item.rendered, item.buttons = terminal.LayoutReply(text, max(1, c.view.Width-2))
				item.columns = c.view.Width
			}

			text = item.rendered
			for _, button := range item.buttons {
				button.Row += row
				c.buttons[button.Row] = button
			}
		case inputPrompt:
			indent = inputPrompt
		case "!":
			indent = terminal.Warning.Render("!") + " "
		case "•", "·":
			indent = terminal.Dim.Render(prefix) + " "
		}

		if prefix != "" {
			text = ansi.Hardwrap(terminal.ExpandTabs(text), max(1, c.view.Width-2), true)
		}

		continuation := "  "
		if prefix == inputPrompt {
			continuation = indent
			first, rest, more := strings.Cut(text, "\n")

			text = terminal.Accent.Render(first)
			if more {
				text += "\n" + rest
			}
		}

		text = strings.ReplaceAll(text, "\n", "\n"+continuation)
		if prefix == "•" || prefix == "·" || prefix == "stats" {
			text = terminal.Dim.Render(text)
		}

		blocks = append(blocks, indent+text)
		row += strings.Count(text, "\n") + 2
	}

	if c.preview != "" {
		width := max(1, c.view.Width-2)
		text := ansi.Hardwrap(terminal.ExpandTabs(terminal.Markdown(c.preview, width)), width, true)
		blocks = append(blocks, "  "+strings.ReplaceAll(text, "\n", "\n  "))
	}

	follow := c.view.AtBottom()
	content := strings.Join(blocks, "\n\n")

	c.content = content

	c.padding = 0
	if c.cleared > 0 && !c.expanded {
		tail := 0
		for i := c.cleared; i < len(blocks) && tail < c.view.Height; i++ {
			if i > c.cleared {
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
	if n == c.cleared || c.thread[n-1].calls == nil || c.thread[n-1].mcp != mcp {
		c.thread = append(c.thread, entry{mcp: mcp})
	}

	last := &c.thread[len(c.thread)-1]
	last.calls = append(last.calls, strings.Map(terminal.Clean, line))
}

// Keep the full names for search and expansion. Only collapse adjacent calls.
func mcpBlock(calls []string, width int, expanded bool) string {
	var lines []string

	for len(calls) > 0 {
		name := calls[0]
		calls = calls[1:]

		if expanded {
			line := ansi.Hardwrap(name, max(1, width-2), true)
			lines = append(lines, terminal.Dim.Render("• "+strings.ReplaceAll(line, "\n", "\n  ")))

			continue
		}

		count := 1
		for len(calls) > 0 && calls[0] == name {
			count++
			calls = calls[1:]
		}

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

		label := terminal.Marker.Render("•") + " " + terminal.Accent.Render(fmt.Sprintf("%-4s", server)) + "  " + tool
		label = ansi.Truncate(label, max(0, width-ansi.StringWidth(suffix)), "…")
		lines = append(lines, label+terminal.Dim.Render(suffix))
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
