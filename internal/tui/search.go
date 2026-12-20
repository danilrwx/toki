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

	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) searchMenu(query string) {
	for i := len(c.thread) - 1; i >= 0; i-- {
		item := c.thread[i]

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
			c.menu = append(c.menu, choice{strconv.Itoa(i), label})

			break
		}
	}
}

func (c *chat) jumpToMatch(index int) {
	query := strings.ToLower(strings.TrimSpace(c.editor.Value()))
	c.closePicker()

	if index < 0 || index >= len(c.thread) {
		return
	}

	item := &c.thread[index]
	if item.fullPrompt != "" {
		item.text = strings.Map(terminal.Clean, item.fullPrompt)

		c.reflow()
	}

	if len(item.calls) > 0 && !c.expanded {
		c.toggleBash()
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
