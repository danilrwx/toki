package cli

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type transcript struct {
	cleared  int
	view     viewport.Model
	drag     *selection
	thread   []entry
	expanded bool
}

func (c *transcript) add(text string) {
	if msg, ok := strings.CutPrefix(text, "! "); ok {
		c.message("!", msg)
		return
	}

	c.message("·", text)
}

func (c *transcript) message(prefix, text string) {
	c.thread = append(c.thread, entry{prefix: prefix, text: strings.Map(clean, text)})
	c.reflow()
}

func (c *transcript) clearScreen() tea.Cmd {
	c.cleared = len(c.thread)
	c.expanded = false
	c.reflow()

	return tea.ClearScreen
}

func (c *transcript) visibleThread() []entry {
	if c.expanded {
		return c.thread
	}

	return c.thread[c.cleared:]
}

func (c *transcript) toggleBash() {
	c.expanded = !c.expanded
	c.reflow()
}

func (c *transcript) reflow() {
	thread := c.visibleThread()

	blocks := make([]string, 0, len(thread))
	for i := range thread {
		item := &thread[i]

		prefix, text := item.prefix, item.text
		if len(item.calls) > 0 {
			prefix = "•"

			text = fmt.Sprintf("Bash ×%d", len(item.calls))
			if c.expanded {
				text += "\n" + strings.Join(item.calls, "\n")
			} else {
				text = ansi.Truncate(text+bashSummary(item.calls), max(1, c.view.Width-2), "…")
			}
		}

		indent := "  "

		switch prefix {
		case "":
			if item.columns != c.view.Width {
				item.rendered = markdown(text, c.view.Width-2)
				item.columns = c.view.Width
			}

			text = item.rendered
		case inputPrompt:
			indent = inputPrompt
		case "!":
			indent = warning.Render("!") + " "
		case "•", "·":
			indent = dim.Render(prefix) + " "
		}

		text = ansi.Hardwrap(text, max(1, c.view.Width-2), true)

		continuation := "  "
		if prefix == inputPrompt {
			continuation = inputPrompt
		}

		text = strings.ReplaceAll(text, "\n", "\n"+continuation)
		if prefix == "•" || prefix == "·" || prefix == "stats" {
			text = dim.Render(text)
		}

		blocks = append(blocks, indent+text)
	}

	follow := c.view.AtBottom()
	c.view.SetContent(strings.Join(blocks, "\n\n"))

	c.view.SetYOffset(c.view.YOffset)

	if follow {
		c.view.GotoBottom()
	}
}

func (c *transcript) recordCommand(line string) {
	n := len(c.thread)
	if n == c.cleared || c.thread[n-1].calls == nil {
		c.thread = append(c.thread, entry{})
	}

	last := &c.thread[len(c.thread)-1]
	last.calls = append(last.calls, strings.Map(clean, line))
}
