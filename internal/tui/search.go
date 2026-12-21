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
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/terminal"
)

var searchKinds = []string{"All", "You", "Toki", "Bash", "MCP", "Errors", "Notices"}

func searchKind(item entry) string {
	switch {
	case item.mcp:
		return "MCP"
	case len(item.calls) > 0:
		return "Bash"
	case item.prefix == inputPrompt:
		return "You"
	case item.prefix == "!":
		return "Errors"
	case item.prefix == "":
		return "Toki"
	default:
		return "Notices"
	}
}

func highlightMatch(text, query string) string {
	query = strings.ToLower(strings.TrimSpace(query))
	lower := strings.ToLower(text)

	at := strings.Index(lower, query)
	if query == "" || at < 0 {
		return text
	}

	start := utf8.RuneCountInString(lower[:at])
	end := start + utf8.RuneCountInString(query)
	r := []rune(text)

	return string(r[:start]) + lipgloss.NewStyle().Underline(true).Render(string(r[start:end])) + string(r[end:])
}

func (c *chat) searchMenu(query string) {
	for i := len(c.thread) - 1; i >= 0; i-- {
		item := c.thread[i]

		kind := searchKind(item)
		if c.searchFilter != 0 && kind != searchKinds[c.searchFilter] {
			continue
		}

		text := item.text
		if item.fullPrompt != "" {
			text = item.fullPrompt
		}

		if len(item.calls) > 0 {
			text = strings.Join(item.calls, "\n")
		}

		if item.prefix == "stats" || text == "" {
			continue
		}

		for line := range strings.SplitSeq(text, "\n") {
			lower := strings.ToLower(line)

			at := strings.Index(lower, query)
			if at < 0 || strings.TrimSpace(line) == "" {
				continue
			}

			// Keep the match visible even on a long line. Case folding can
			// change the byte length, so count runes before slicing the original.
			if ahead := utf8.RuneCountInString(lower[:at]); ahead > 16 {
				line = "…" + string([]rune(line)[ahead-16:])
			}

			label := strings.TrimSpace(strings.Map(terminal.Clean, line))
			c.menu = append(c.menu, choice{strconv.Itoa(i), kind + " · " + label})

			break
		}
	}
}

func (c *chat) jumpToMatch(index int) {
	query := strings.ToLower(strings.TrimSpace(c.editor.Value()))
	c.matchQuery = query
	c.matchPos = c.selected

	c.matches = c.matches[:0]
	for _, item := range c.menu {
		n, err := strconv.Atoi(item.value)
		if err == nil {
			c.matches = append(c.matches, n)
		}
	}

	c.closePicker()
	c.showMatch(index, query)
}

func (c *chat) showMatch(index int, query string) {
	if index < 0 || index >= len(c.thread) {
		return
	}

	item := &c.thread[index]
	if item.fullPrompt != "" {
		item.text = strings.Map(terminal.Clean, item.fullPrompt)

		c.reflow()
	}

	if len(item.calls) > 0 && (!c.expanded || !c.toolDetails) {
		c.expanded, c.toolDetails = true, true
		c.reflow()
	}

	c.layout()

	row := item.row

	end := c.view.TotalLineCount()
	if index+1 < len(c.thread) {
		end = c.thread[index+1].row
	}

	for i, line := range strings.Split(c.content, "\n") {
		if i >= end {
			break
		}

		if i >= row && strings.Contains(strings.ToLower(ansi.Strip(line)), query) {
			row = i
			break
		}
	}

	c.view.SetYOffset(row)
}

// Keep the transcript visible and reserve two border rows only when they fit.
func (c *chat) searchBorders() int {
	if c.picker == "search" && len(c.menu) > 0 && c.width >= 48 && c.height >= c.editorRows()+c.activityRows()+c.queueHeight()+10 {
		return 2
	}

	return 0
}
