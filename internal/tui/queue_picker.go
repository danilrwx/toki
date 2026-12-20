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
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/terminal"
)

type queuePicker struct {
	items    []queuedInput
	steering int
	selected uint64
	notice   string
}

func (c *chat) refreshQueuePicker() {
	p := c.queuePicker
	if p == nil {
		return
	}

	pending := c.steer.snapshot()
	p.steering = len(pending)
	// Keep the selected ID even if the worker has accepted it. Do not
	// retarget an edit or removal until the user moves the selection.
	p.items = append(pending, c.queue...)
	if len(p.items) > 0 && p.selected == 0 {
		p.selected = p.items[0].id
	}
}

func (p *queuePicker) index() int {
	return slices.IndexFunc(p.items, func(item queuedInput) bool { return item.id == p.selected })
}

func (c *chat) queuePickerKey(key string) bool {
	p := c.queuePicker
	p.notice = ""
	i := p.index()

	switch key {
	case "esc", "alt+up", "ctrl+c":
		c.queuePicker = nil
		return key != "ctrl+c"
	case "up", "down":
		n := len(p.items)
		if n == 0 {
			return true
		}

		next := (i + 1) % n
		if key == "up" {
			next = (max(0, i) - 1 + n) % n
		}

		p.selected = p.items[next].id
	case "ctrl+up", "ctrl+down":
		if i < 0 {
			return true
		}

		step := 1
		if key == "ctrl+up" {
			step = -1
		}

		if i < p.steering {
			c.steer.reorder(p.selected, step)
		} else {
			reorderQueued(c.queue, p.selected, step)
		}
	case "enter", "delete", "ctrl+d", "tab":
		if i < 0 {
			return true
		}

		steering := i < p.steering

		item := p.items[i]
		if key == "tab" && steering && len(c.queue) == queueLimit {
			p.notice = "Queue full · message kept"
			return true
		}

		keepDraft := key == "enter" && (c.editor.Value() != "" || len(c.images) > 0)
		if keepDraft && c.queueDraft != nil {
			p.notice = "Send the current edit before opening another"
			return true
		}

		if steering {
			if !c.steer.remove(item.id) {
				c.refreshQueuePicker()
				return true
			}
		} else {
			if key == "tab" && !c.steer.push(item) {
				p.notice = "Steering full · message kept"
				return true
			}

			removeQueued(&c.queue, item.id)
		}

		switch key {
		case "enter":
			if keepDraft {
				draft := c.currentInput()
				c.queueDraft = &draft
			}

			c.queuePicker = nil
			c.setDraft(item.Input)
			c.pos = len(c.history)
		case "tab":
			if steering {
				c.queue = append(c.queue, item)
			}
		default:
			c.refreshQueuePicker()

			if len(p.items) == 0 {
				c.queuePicker = nil
			} else {
				p.selected = p.items[min(i, len(p.items)-1)].id
			}
		}
	}

	return true
}

func (c *chat) queuePickerHeight() int {
	return min(len(c.queuePicker.items)+1, 7, max(0, c.height-c.editor.Height()-3-c.activityRows()))
}

func (c *chat) queuePickerRows() []string {
	h := c.queuePickerHeight()
	if h == 0 {
		return nil
	}

	p := c.queuePicker
	if len(p.items) == 0 {
		return []string{terminal.Dim.Render(ansi.Truncate("No pending messages · Esc Back", c.width, "…"))}
	}

	i := p.index()
	n := max(1, h-1)
	start := min(max(0, i-n/2), len(p.items)-n)
	rows := make([]string, 0, h)

	for idx, item := range p.items[start : start+n] {
		group := "Queue"
		if start+idx < p.steering {
			group = "Steering"
		}

		line := fmt.Sprintf("%s · %s", group, queueItemText(item))

		prefix := "   "
		if start+idx == i {
			prefix = terminal.Marker.Render(" ❯ ")
			line = terminal.Accent.Render(line)
		}

		rows = append(rows, ansi.Truncate(prefix+line, c.width, "…"))
	}

	if h > n {
		hint := p.notice
		if hint == "" {
			hint = "↑↓ Select · Enter Edit · Del Remove · Tab Move · Ctrl+↑↓ Reorder · Esc Back"
			if i < 0 {
				hint = "Message already accepted · ↑↓ Select another"
			}
		}

		rows = append(rows, terminal.Dim.Render(ansi.Truncate(hint, c.width, "…")))
	}

	return rows
}

func queueItemText(item queuedInput) string {
	return strings.Join(strings.Fields(strings.Map(terminal.Clean, imageLabel(len(item.Images))+item.Text)), " ")
}
