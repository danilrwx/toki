// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"fmt"
	"strings"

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
