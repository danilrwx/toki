// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

type notificationState struct {
	program                          string
	kitty, tmux, focusKnown, focused bool
	count                            int
	elapsed                          time.Duration
}

func (c *chat) notify(m result) {
	n := &c.notices
	n.count++
	n.elapsed += m.elapsed

	if c.cancel != nil {
		return
	}

	count, elapsed := n.count, n.elapsed
	n.count, n.elapsed = 0, 0

	cfg := c.cfg.UI.Notifications
	if c.terminal == nil || cfg.Enabled != nil && !*cfg.Enabled || errors.Is(m.err, context.Canceled) {
		return
	}

	if n.focusKnown && n.focused && (cfg.OnlyUnfocused == nil || *cfg.OnlyUnfocused) {
		return
	}

	after := 15 * time.Second
	if cfg.After != nil {
		after = *cfg.After
	}

	if elapsed < after && m.err == nil {
		return
	}

	text := "Task completed · " + elapsed.Round(time.Second).String()
	if count > 1 {
		text = fmt.Sprintf("%d tasks completed", count)
	}

	if m.err != nil {
		text = "Request failed"
	}
	// Only fixed labels and counters go to the terminal, never provider text.
	seq := "\a"

	switch {
	case n.kitty:
		seq = "\x1b]99;i=toki:d=1;Toki · " + text + "\x1b\\"
	case n.program == "iTerm.app" || n.program == "WezTerm" || n.program == "ghostty":
		seq = "\x1b]9;Toki · " + text + "\a"
	case n.program == "vscode":
		seq = "\x1b]777;notify;Toki;" + text + "\a"
	}

	if n.tmux && seq != "\a" {
		seq = "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
	}

	_, _ = io.WriteString(c.terminal, seq)
}
