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
	"context"
	"fmt"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strings"

	"github.com/danilrwx/toki/internal/terminal"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
)

const (
	maxImages   = 4
	imagePrompt = "Describe the attached screenshot(s)."
)

// Restoring several queued messages can combine more than four attachments.
func (c *chat) validImages() bool {
	if len(c.images) <= maxImages {
		return true
	}

	c.add("Up to 4 images per message · Esc removes last")

	return false
}

// These callbacks are per chat. Terminal tests can replace just one operation.
type terminalActions struct {
	readLimits func(context.Context) (agent.Limits, error)
	paste      func(context.Context) terminal.ClipboardResult
	copyText   func(string) error
	edit       func(context.Context, string) tea.Cmd
}

func imageLabel(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "[Image] "
	default:
		return fmt.Sprintf("[Images ×%d] ", n)
	}
}

func (c *chat) pasteClipboard() tea.Cmd {
	if c.pasting {
		return nil
	}

	c.pasting = true
	ctx := c.ctx

	read := c.paste
	if read == nil {
		read = terminal.ReadClipboard
	}

	return func() tea.Msg { return read(ctx) }
}

type clipboardCopied struct{ viaTerminal bool }

func (c *chat) copyLastAnswer() tea.Cmd {
	if strings.TrimSpace(c.lastAnswer) == "" {
		c.add("No answer to copy")
		return nil
	}

	return c.copyClipboard(c.lastAnswer, true)
}

func (c *chat) copyClipboard(text string, notify bool) tea.Cmd {
	out, write, ctx := c.terminal, c.copyText, c.ctx
	if write == nil {
		write = func(text string) error { return terminal.WriteClipboard(ctx, text) }
	}

	return func() tea.Msg {
		if err := write(text); err != nil {
			if out == nil {
				return pasteError{err}
			}
			// OSC 52 has no acknowledgement from the terminal.
			if _, err := io.WriteString(out, ansi.SetSystemClipboard(text)); err != nil {
				return pasteError{err}
			}

			if notify {
				return clipboardCopied{viaTerminal: true}
			}
		} else if notify {
			return clipboardCopied{}
		}

		return nil
	}
}
