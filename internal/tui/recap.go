// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

type sessionPreview struct {
	recap     string
	offset    int
	stopRecap context.CancelFunc
	loading   bool
}

// Recaps read only the last exchange, but never leave a preview spinning on a
// stalled filesystem after sleep or a dropped message.
const recapTimeout = 15 * time.Second

type recapResult struct {
	panel *sessionPreview
	text  string
}

type previewTimeout struct{ panel *sessionPreview }

func (c *sessionBrowser) previewSession() tea.Cmd {
	if len(c.menu) == 0 {
		return nil
	}

	id := c.selectedID()
	for _, s := range c.sessions {
		if s.ID != id {
			continue
		}

		if c.preview != nil {
			c.preview.stopRecap()
		}

		ctx, cancel := context.WithTimeout(c.ctx, recapTimeout)
		p := &sessionPreview{recap: "Loading recap…", stopRecap: cancel, loading: true}
		c.preview = p

		run := func() tea.Msg {
			defer cancel()

			r, err := s.Recap(ctx)
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) {
					return recapResult{p, "Recap timed out · reopen the preview"}
				}

				return recapResult{p, "Cannot read the saved conversation"}
			}

			return recapResult{p, recapText(r)}
		}

		// Clear the placeholder even if the result message never arrives after wake.
		expire := tea.Tick(recapTimeout+5*time.Second, func(time.Time) tea.Msg { return previewTimeout{p} })

		return tea.Batch(run, expire)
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

func (p sessionPreview) recapView(width, height int) string {
	inner, n := panelSize(width, height)
	return panelScreen("Recap", p.recapRows(inner, n), recapHint, width, height)
}

const recapHint = "↑↓ scroll · Ctrl+R/Esc back to sessions"

func (p sessionPreview) recapRows(width, n int) []string {
	rows := strings.Split(ansi.Wrap(p.recap, width, ""), "\n")
	start := min(p.offset, max(0, len(rows)-n))

	return rows[start:min(start+n, len(rows))]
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

func (c *sessionBrowser) splitRecap() string {
	inner, n := panelSize(c.width, c.height)
	left := (inner - 3) / 2
	right := c.preview.recapRows(inner-left-3, n-1)
	rows := make([]string, n)
	join := func(a, b string) string {
		a = ansi.Truncate(a, left, "…")
		return a + strings.Repeat(" ", left-ansi.StringWidth(a)) + terminal.Dim.Render(" │ ") + b
	}
	rows[0] = join(terminal.Accent.Render("Sessions"), terminal.Accent.Render("Recap"))
	count := min(len(c.menu), n-1)
	start := c.menuStart(count)

	for i := range n - 1 {
		var item, detail string
		if i < count {
			item = panelSelection(c.sessionLabel(c.menu[start+i], left-selectionWidth), start+i == c.selected)
		}

		if i < len(right) {
			detail = right[i]
		}

		rows[i+1] = join(item, detail)
	}

	return panelScreen("Resume session", rows, recapHint, c.width, c.height)
}

func (p *sessionPreview) recapKey(key tea.KeyMsg) bool {
	if key.Paste {
		return false
	}

	switch key.String() {
	case "ctrl+r", "esc", "q", "ctrl+c", "enter":
		p.stopRecap()
		return true
	case "up", "k", "ctrl+p":
		p.offset = max(0, p.offset-1)
	case "down", "j", "ctrl+n":
		p.offset++
	}

	return false
}
