// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

type recapResult struct {
	panel *statsPanel
	text  string
}

func (c *chat) previewSession() tea.Cmd {
	if len(c.menu) == 0 || c.cancel != nil {
		return nil
	}

	id := strings.TrimPrefix(c.menu[c.selected].value, "/resume ")
	for _, s := range c.sessions {
		if s.ID != id {
			continue
		}

		ctx, cancel := context.WithCancel(c.ctx)
		p := &statsPanel{recap: "Loading recap…", stopRecap: cancel}
		c.statsPanel = p

		return func() tea.Msg {
			defer cancel()

			r, err := s.Recap(ctx)
			if err != nil {
				return recapResult{p, "Cannot read the saved conversation"}
			}

			return recapResult{p, recapText(r)}
		}
	}

	return nil
}

func recapLine(s string, width int) string {
	return ansi.Truncate(strings.Join(strings.Fields(strings.Map(terminal.Clean, s)), " "), width, "…")
}

func recapMetrics(r agent.Recap) string {
	text := fmt.Sprintf("%d tool calls", r.Tools)
	if r.Reply != nil {
		text += " · " + turnStats(r.Reply.Elapsed, r.Reply.Turn)
		if cost := costLabel(r.Reply.Turn); cost != "" {
			text += " · " + cost
		}
	}

	return text
}

func recapText(r agent.Recap) string {
	if r.Draft {
		return "Draft · no completed turn"
	}

	var lines []string
	if r.Failed {
		lines = append(lines, "Last request failed or was interrupted")
	}

	if r.Running {
		lines = append(lines, "Unfinished turn · tool outcomes may be unknown")
	}

	if r.Prompt != "" || r.Images > 0 {
		lines = append(lines, "Last prompt", recapLine(imageLabel(r.Images)+r.Prompt, 500))
	}

	if r.Answer != "" {
		lines = append(lines, "", "Last answer", recapLine(r.Answer, 1600))
	}

	if len(r.Calls) > 0 {
		lines = append(lines, "", "Recent tool calls")
		for _, call := range r.Calls {
			lines = append(lines, "• "+recapLine(call, 160))
		}
	}

	if len(lines) == 0 {
		return "No conversation yet"
	}

	return strings.Join(append(lines, "", recapMetrics(r)), "\n")
}

func (p statsPanel) recapView(width, height int) string {
	rows := strings.Split(ansi.Wrap(p.recap, width, ""), "\n")
	n := min(len(rows), height-2)
	start := min(p.offset, len(rows)-n)

	return terminal.Accent.Render("Recap") + "\n" + strings.Join(rows[start:start+n], "\n") + "\n" + ansi.Truncate("↑↓ scroll · Ctrl+R/Esc back to sessions", width, "…")
}

const recapAfter = 30 * time.Minute

func (c *chat) resumeRecap(now time.Time) {
	c.lastActive = c.agent.Session().PreviousActivity()
	c.returnToChat(now)
}

// Show the reminder on return, never on a background timer. It is not a
// reply: copying, branching, resuming and provider requests ignore it.
func (c *chat) returnToChat(now time.Time) {
	last := c.lastActive

	c.lastActive = now
	if last.IsZero() || now.Sub(last) < recapAfter || c.recapShown || c.cancel != nil || c.hasDraft() || !c.view.AtBottom() {
		return
	}

	r := c.agent.Session().LastRecap()
	if r.Draft || r.Running || r.Failed || r.Answer == "" || r.Prompt == "" && r.Images == 0 {
		return
	}

	if !r.At.IsZero() && now.Sub(r.At) < recapAfter {
		return
	}

	c.recapShown = true
	width := max(30, min(100, c.width-12))
	c.message("·", strings.Join([]string{
		"Recap · " + elapsedMinutes(now.Sub(last)) + " away · " + recapMetrics(r),
		"Task    " + recapLine(imageLabel(r.Images)+r.Prompt, width),
		"Answer  " + recapLine(r.Answer, width*2),
	}, "\n"))
}

func (c *chat) splitRecap() string {
	w := c.width/2 - 2
	rows := make([]string, c.height)
	rows[0] = "Sessions"
	n := min(len(c.menu), c.height-2)

	start := c.menuStart(n)
	for i, item := range c.menu[start : start+n] {
		prefix := "  "
		if i+start == c.selected {
			prefix = "❯ "
		}

		rows[i+1] = prefix + singleLine(item.detail)
	}

	right := strings.Split(c.statsPanel.recapView(c.width-w-3, c.height), "\n")
	for i, line := range rows {
		left := ansi.Truncate(line, w, "…")

		rows[i] = left + strings.Repeat(" ", w-ansi.StringWidth(left)) + " │ "
		if i < len(right) {
			rows[i] += right[i]
		}
	}

	return strings.Join(rows, "\n")
}
