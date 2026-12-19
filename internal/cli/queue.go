package cli

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (c *chat) enqueue(text string) {
	if c.cancel == nil || c.stopping || c.generating {
		return
	}

	if strings.TrimSpace(text) == "" {
		c.setInput("/queue ")
		return
	}

	if len(c.queue) >= 16 {
		c.add("Queue full · draft kept")
		return
	}

	c.queue = append(c.queue, c.expand(text))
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

	if c.steer.Len() > 0 {
		cmd := c.runTurn(strings.Join(c.steer.Take(), "\n"))
		c.showDelivered()

		return cmd
	}

	next := c.queue[0]
	c.queue = c.queue[1:]
	c.history = append(c.history, next)
	c.pos = len(c.history)
	c.message(inputPrompt, previewPrompt(next))

	return c.runTurn(next)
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
