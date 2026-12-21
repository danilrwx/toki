// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPathPrompt(t *testing.T) {
	c := testChat(t)

	const path = "/home/dir"
	c.setInput(path)

	if len(c.menu) != 0 {
		t.Fatal("path opened command menu")
	}

	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.cancel == nil || c.submitted == nil || c.submitted.Text != path {
		t.Fatal("path was not sent as a prompt")
	}
	defer c.cancel()

	const followup = "/tmp/test.go check this file"
	c.setInput(followup)
	c.key(tea.KeyMsg{Type: tea.KeyCtrlQ})

	if len(c.queue) != 1 || c.queue[0].Text != followup {
		t.Fatal("path prompt was not queued")
	}
}

func TestSlashCommandBoundary(t *testing.T) {
	for _, text := range []string{"/", "/help", "/unknown", "/model provider/model", "/queue /home/dir"} {
		if !IsSlashCommand(text) {
			t.Errorf("expected a command: %q", text)
		}
	}

	for _, text := range []string{"hello", "/home/dir", "/home/dir\ncheck this", "/tmp/", "/help/file"} {
		if IsSlashCommand(text) {
			t.Errorf("expected a prompt: %q", text)
		}
	}
}
