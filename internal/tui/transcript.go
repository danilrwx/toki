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
	prose            map[int]proseRow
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

// Markers occupy the left gutter; explicit block padding takes precedence.
func chatInset(width int) int {
	if width < 32 {
		return 0
	}

	return 2
}

func alignSurface(box terminal.Surface, b theme.Block) terminal.Surface {
	if b.X == nil && box.Width >= 8 {
		box.Right = 2
		box.Left = max(0, box.Right-ansi.StringWidth(box.Marker))
	}

	return box
}

type proseRow struct {
	inset, end int
	before     string
}

func frameProse(box terminal.Surface, lines []string, breaks map[int]string) map[int]proseRow {
	top := box.Pad
	if box.Top {
		top++
	}

	inset := box.Left + ansi.StringWidth(box.Marker)

	rows := make(map[int]proseRow, len(breaks))
	for i, before := range breaks {
		// Bound selection before the surface pads the row with spaces.
		rows[top+i] = proseRow{inset, inset + ansi.StringWidth(lines[i]), before}
	}

	return rows
}

func (c *transcript) layoutReply(item *entry, row int) string {
	if item.columns != c.view.Width {
		a := c.appearance
		a.DisableHyperlinks = a.DisableHyperlinks || c.noColor

		box := terminal.NewSurface(a.Reply, c.view.Width, c.palette, a.ReplyBackground, "")
		box = alignSurface(box, a.Reply)

		text, buttons, breaks := terminal.LayoutStyledReply(item.text, box.Inner(), c.palette, c.codeBackground != nil, a)

		lines := strings.Split(text, "\n")
		item.prose = frameProse(box, lines, breaks)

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

	for i, line := range item.prose {
		c.prose[row+i] = line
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

func (c *transcript) userBlock(text string, row int) string {
	b := c.appearance.User
	shade := c.promptBackground != nil && c.view.Width >= 8
	box := messageSurface(b, c.view.Width, c.palette, shade)

	breaks := make(map[int]string)

	lines := strings.Split(terminal.WrapText(terminal.ExpandTabs(text), box.Inner(), 0, breaks), "\n")
	for i, line := range frameProse(box, lines, breaks) {
		c.prose[row+i] = line
	}

	if !shade && b.Bold == "" {
		lines[0] = terminal.Accent.Render(lines[0])
	}

	for i := range lines {
		lines[i] = box.Prefix(i) + lines[i]
	}

	return box.Frame(lines)
}

func noticeMargin(width int, a theme.Appearance) string {
	inset := chatInset(width)
	if a.Reply.X != nil {
		inset = min(*a.Reply.X, max(0, (width-4)/2))
	}

	return strings.Repeat(" ", inset)
}

func (c *transcript) reflow() {
	thread := c.thread

	blocks := make([]string, 0, len(thread))
	c.buttons = make(map[int]terminal.Button)
	c.prose = make(map[int]proseRow)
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

			block := toolBlock(thread[i:end], c.view.Width-min(2, max(0, c.view.Width-32)), c.expanded, c.toolDetails, c.noColor, c.appearance)
			i = end - 1

			blocks = append(blocks, block)
			row += strings.Count(block, "\n") + 2

			continue
		}

		prefix, text := item.prefix, item.text

		indent := "  "
		margin := ""

		switch prefix {
		case "", inputPrompt:
			var block string
			if prefix == "" {
				block = c.layoutReply(item, row)
			} else {
				block = c.userBlock(text, row)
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
		case "!", "•", "·":
			margin = noticeMargin(c.view.Width, c.appearance)

			indent = terminal.Dim.Render(prefix) + " "
			if prefix == "!" {
				indent = terminal.Warning.Render(prefix) + " "
			}
		}

		text = ansi.Hardwrap(terminal.ExpandTabs(text), max(1, c.view.Width-2-len(margin)-chatInset(c.view.Width)), true)

		text = strings.ReplaceAll(text, "\n", "\n"+margin+"  ")
		if prefix == "•" || prefix == "·" || prefix == "stats" && item.rendered == "" {
			text = terminal.Dim.Render(text)
		}

		blocks = append(blocks, margin+indent+text)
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

func (c *transcript) appendHistoryEntry(item agent.Entry) {
	switch item.Kind {
	case agent.UserEntry:
		c.thread = append(c.thread, promptEntry(item.Text, len(item.Images)))
	case agent.AnswerEntry:
		c.appendReply(item.Text)

		if item.Reply != nil {
			c.thread = append(c.thread, replyEntry(*item.Reply))
		}
	case agent.FailureEntry:
		label := strings.Map(terminal.Clean, item.Text)
		if item.RanTool {
			label += " · commands may already have run"
		}

		c.thread = append(c.thread, entry{prefix: "!", text: label})
	case agent.ShellEntry:
		c.thread = append(c.thread, entry{prefix: "·", text: strings.Map(terminal.Clean, item.Text)})
	case agent.CommandEntry:
		c.recordCommand("$ " + item.Text)
	case agent.ResultEntry:
		if item.Finished != nil {
			if item.Finished.ChildID != 0 {
				c.recordAgent(item.Finished.ChildID, item.Finished.Task, item.Arguments)
			} else if item.Finished.Name != "bash" {
				c.recordTool(item.Finished.Name, true)
				c.thread[len(c.thread)-1].arguments = safeToolArguments(item.Arguments)
			}

			c.finishTool(*item.Finished)
		}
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
	started time.Time
	live    time.Duration
	done    int
	elapsed time.Duration
	failed  bool
}

func (c *transcript) finishTool(done agent.ToolFinished) {
	i := len(c.thread) - 1
	for i >= 0 && (len(c.thread[i].calls) == 0 || done.ChildID != 0 && c.thread[i].childID != done.ChildID) {
		i--
	}

	if i < 0 {
		return
	}

	item := &c.thread[i]
	if item.tools.done >= len(item.calls) {
		return
	}

	item.tools.started = time.Time{}
	item.tools.live = 0
	item.finished = append(item.finished, done)
	item.tools.done++
	item.tools.elapsed += done.Elapsed
	item.tools.failed = item.tools.failed || !done.Success
}

const toolLookupLabel = "Lookup"

func toolParts(name string) (string, string) {
	switch name {
	case "tool_search":
		return toolLookupLabel, ""
	case "recall_image":
		return "Screenshot", ""
	case "background":
		return "Monitor", ""
	}

	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		if id, action, found := strings.Cut(rest, "__"); found && id != "" && action != "" && !strings.Contains(action, "__") {
			if short, ok := strings.CutPrefix(action, id+"_"); ok && short != "" {
				action = short
			}

			return strings.ToUpper(id[:1]) + id[1:], action
		}
	}

	return "MCP", name
}

func toolTime(d time.Duration) string {
	switch {
	case d < 100*time.Millisecond:
		return "<0.1s"
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", d/time.Minute, d/time.Second%60)
	case d < 100*time.Hour:
		return fmt.Sprintf("%dh%02dm", d/time.Hour, d/time.Minute%60)
	default:
		return ">99h"
	}
}

func (s toolSummary) prefix(count, countWidth, width int, a theme.Appearance) string {
	mark := ink(green, "✓")
	icon := "✅"

	if s.done < count {
		mark = ink(cyan, "•")
		icon = "⏳"

		if !a.Static && s.live > 0 {
			mark = ink(cyan, []string{"◐", "◓", "◑", "◒"}[s.live/(250*time.Millisecond)%4])
		}
	} else if s.failed {
		mark = ink(red, "✗")
		icon = "❌"
	}

	if a.Emoji {
		mark = icon
	}

	prefix := toolMargin(width, a)
	if a.ToolDivider == "left" && width >= 32 {
		prefix += terminal.Dim.Render("│ ")
	}

	if !a.HideToolTime && width >= 28 {
		duration := ""
		if s.done == count || s.live > 0 {
			duration = toolTime(s.elapsed + s.live)
		}

		clock := terminal.Dim.Render(fmt.Sprintf("%6s", duration))
		if a.ToolTimeFirst {
			prefix += clock + "  " + mark
		} else {
			prefix += mark + " " + clock
		}
	} else {
		prefix += mark
	}

	if a.ToolDivider == "" && width >= 32 {
		prefix += terminal.Dim.Render(" │ ")
	} else {
		prefix += " "
	}

	if countWidth > 0 {
		label := ""
		if count != 1 || !a.HideSingleToolCount {
			label = "×" + strconv.Itoa(count)
			prefix += terminal.Dim.Render(label)
		}

		prefix += strings.Repeat(" ", countWidth-ansi.StringWidth(label)+1)
	}

	return prefix
}

func toolMargin(width int, a theme.Appearance) string {
	if width < 32 {
		return ""
	}

	if a.ToolMargin != nil {
		return strings.Repeat(" ", *a.ToolMargin)
	}

	return strings.Repeat(" ", chatInset(width))
}

func (s toolSummary) groupedLine(server, action string, count, countWidth, nameWidth, width int, a theme.Appearance) string {
	prefix := s.prefix(count, countWidth, width, a)

	label := toolName(server)
	if server == "Agent" {
		label = ink(violet, server)
	}

	if action != "" {
		label += strings.Repeat(" ", 1+max(0, nameWidth-ansi.StringWidth(server))) + terminal.Dim.Render(action)
	}

	return ansi.Truncate(prefix+label, width, "…")
}

// In compact mode only adjacent calls to the same MCP tool share a row.
func toolGroupSize(entries []entry) int {
	first := entries[0]

	n := 1
	for first.mcp && first.childID == 0 && n < len(entries) && entries[n].mcp && entries[n].childID == 0 && entries[n].calls[0] == first.calls[0] {
		n++
	}

	return n
}

func toolCountWidth(entries []entry, expanded, details bool) int {
	largest := 1

	for len(entries) > 0 {
		n, count := 1, 1
		if !expanded {
			n = toolGroupSize(entries)

			count = n
		}

		if !entries[0].mcp && (!expanded || !details) {
			count = len(entries[0].calls)
		}

		largest = max(largest, count)
		entries = entries[n:]
	}

	if largest == 1 {
		return 0
	}

	return 1 + len(strconv.Itoa(largest))
}

func groupedTools(entries []entry, countWidth, width int, a theme.Appearance) string {
	type toolRow struct {
		server, action string
		count          int
		summary        toolSummary
	}

	var groups []toolRow

	row := entries[0].row
	nameWidth := 0

	var (
		total, done int
		elapsed     time.Duration
	)

	for len(entries) > 0 {
		n := toolGroupSize(entries)
		item := &entries[0]
		item.row = row
		count := len(item.calls)
		summary := item.tools
		server, action := "Bash", ""

		if item.mcp {
			name := item.calls[0]

			server, action = toolParts(name)
			if item.childID != 0 {
				server, action = "Agent", item.text
			}

			for i := 1; i < n; i++ {
				entries[i].row = row
				next := entries[i].tools
				summary.done += next.done
				summary.elapsed += next.elapsed
				summary.live += next.live
				summary.failed = summary.failed || next.failed
			}

			count = n
		} else {
			quoted := make([]string, count)
			for i, call := range item.calls {
				quoted[i] = "$ " + strconv.Quote(strings.TrimPrefix(call, "$ "))
			}

			action = terminal.ExpandTabs(strings.TrimPrefix(terminal.BashSummary(quoted), " · "))
		}

		entries = entries[n:]

		if a.ToolColumn == 1 && action != "" {
			nameWidth = max(nameWidth, ansi.StringWidth(server))
		}

		groups = append(groups, toolRow{server, action, count, summary})
		row++
		total += count
		done += summary.done
		elapsed += summary.elapsed
	}

	if a.ToolColumn > 1 {
		nameWidth = a.ToolColumn
	}

	if width < 32 {
		nameWidth = min(nameWidth, 4)
	} else if a.ToolColumn == 1 {
		nameWidth = min(nameWidth, 6)
	}

	lines := make([]string, 0, len(groups)+1)
	for _, group := range groups {
		lines = append(lines, group.summary.groupedLine(group.server, group.action, group.count, countWidth, nameWidth, width, a))
	}

	if a.ToolTotals && done == total && total > 1 {
		text := fmt.Sprintf("%d calls", total)
		if !a.HideToolTime {
			text += " · " + toolTime(elapsed)
		}

		lines = append(lines, terminal.Dim.Render(ansi.Truncate(toolMargin(width, a)+text, width, "…")))
	}

	return strings.Join(lines, "\n")
}

// Keep the full names for search and expansion. Only collapse adjacent calls.
func toolBlock(entries []entry, width int, expanded, details, noColor bool, a theme.Appearance) string {
	var lines []string

	countWidth := toolCountWidth(entries, expanded, details)
	if !expanded {
		return groupedTools(entries, countWidth, width, a)
	}

	indent := strings.Repeat(" ", ansi.StringWidth(toolSummary{}.prefix(1, countWidth, width, a)))
	inner := max(1, width-len(indent))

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

					text, changed := item.formatted[i].render(call, max(3, inner+2), noColor, a)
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

					lines = append(lines, ansi.Truncate(status.prefix(1, countWidth, width, a)+label, width, "…"))
					row++

					pad := indent[:max(0, len(indent)-2)]
					lines = append(lines, pad+strings.ReplaceAll(text, "\n", "\n"+pad))
					row += 1 + strings.Count(text, "\n")
				}

				continue
			}

			lines = append(lines, item.tools.groupedLine("Bash", "", len(item.calls), countWidth, 0, width, a))
			row++

			summaries := make([]string, 0, len(item.calls))
			for _, call := range item.calls {
				first, _, multiline := strings.Cut(call, "\n")
				if multiline {
					first += fmt.Sprintf(" · %d lines", 1+strings.Count(call, "\n"))
				}

				summaries = append(summaries, ansi.Truncate(singleLine(first), inner, "…"))
			}

			commands := strings.Join(summaries, "\n")
			text := indent + strings.ReplaceAll(commands, "\n", "\n"+indent)
			text = terminal.Dim.Render(text)
			lines = append(lines, text)
			row += 1 + strings.Count(commands, "\n")

			continue
		}

		name := item.calls[0]
		switch name {
		case "tool_search":
			name = toolLookupLabel
		case "recall_image":
			name = "Screenshot"
		case "background":
			name = "Monitor"
		}

		if item.childID != 0 {
			name = "Agent  " + agentSummary(item)
		}

		line := ansi.Hardwrap(name, inner, true)

		label := strings.ReplaceAll(line, "\n", "\n"+indent)
		if item.childID != 0 {
			label = ink(violet, label)
		} else {
			label = toolName(label)
		}

		lines = append(lines, item.tools.prefix(1, countWidth, width, a)+label)
		row += 1 + strings.Count(line, "\n")

		if details && item.arguments != "" {
			args := item.arguments
			if !noColor && !a.Monochrome && !a.PlainTools {
				args = terminal.HighlightCode("json", args)
			}

			args = ansi.Hardwrap(terminal.ExpandTabs(args), inner, true)
			lines = append(lines, indent+strings.ReplaceAll(args, "\n", "\n"+indent))
			row += 1 + strings.Count(args, "\n")
		}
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
