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

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
)

func (c *chat) enqueue(text string) {
	if c.cancel == nil || c.stopping || c.generating {
		return
	}

	if strings.TrimSpace(text) == "" && len(c.images) > 0 {
		text = imagePrompt
	}

	if strings.TrimSpace(text) == "" {
		c.setInput("/queue ")
		return
	}

	if len(c.queue) >= 16 {
		c.add("Queue full · draft kept")
		return
	}

	c.queue = append(c.queue, agent.Input{Text: c.expand(text), Images: c.images})
	c.images = nil
	c.pastes = nil
	c.setInput("")
	c.pos = len(c.history)
}

// A queued message starts its own turn only after a successful save. Late
// steering still takes precedence. The existing pulse timer continues.
func (c *chat) continueWork(ok bool) tea.Cmd {
	if c.steer.Len() == 0 && len(c.queue) == 0 {
		return nil
	}

	if !ok || c.stopping {
		c.editPending()
		c.add("Not sent · restored to draft")

		return nil
	}

	if first, ok := c.steer.Next(); ok {
		cmd := c.runTurn(first.Text, first.Images...)
		c.showDelivered()

		return cmd
	}

	next := c.queue[0]
	c.queue[0] = agent.Input{}
	c.queue = c.queue[1:]
	c.history = append(c.history, next.Text)
	c.pos = len(c.history)
	c.message(inputPrompt, imageLabel(len(next.Images))+previewPrompt(next.Text))

	return c.runTurn(next.Text, next.Images...)
}

// Bubble Tea v1 exposes unrecognized CSI sequences as a printable byte list.
// Only check non-key messages: pasted text must never trigger this shortcut.
func isCtrlEnter(msg tea.Msg) bool {
	seq, ok := msg.(fmt.Stringer)
	if !ok {
		return false
	}

	switch seq.String() {
	case "?CSI[49 51 59 53 117]?", // CSI 13;5u (CSI-u)
		"?CSI[50 55 59 53 59 49 51 126]?": // CSI 27;5;13~ (xterm)
		return true
	}

	return false
}
