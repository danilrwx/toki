// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
)

func TestStatusDuringResponse(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)

		close(started)
		<-release
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":\"Done\"},\"finish_reason\":\"stop\"}]}\ndata: [DONE]\n")
	}))
	defer server.Close()

	home := t.TempDir()

	s, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	model := agent.Model{ID: "test", URL: server.URL, NoAuth: true}

	a, err := s.Start(model, "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	c := testChat(t)
	c.cfg.Models["main"] = model
	c.open(a)
	cmd := c.runTurn(agent.Input{Text: "hello"})

	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request not started")
	}

	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}

		c.finish()
	})

	for _, input := range []string{"/status", "/usage week", "/status savings"} {
		c.setInput(input)
		c.key(tea.KeyMsg{Type: tea.KeyEnter})

		if c.statsPanel == nil || c.cancel == nil {
			t.Fatalf("%s did not open during response", input)
		}

		if input == "/status savings" {
			if c.statsPanel.savings != nil || !strings.Contains(c.View(), "Savings are available") {
				t.Fatal(c.View())
			}
		} else {
			c.key(tea.KeyMsg{Type: tea.KeyEsc})

			if c.statsPanel != nil || c.cancel == nil {
				t.Fatal("closing status cancelled response")
			}
		}
	}

	close(release)

	select {
	case msg := <-done:
		c.Update(msg)
	case <-time.After(5 * time.Second):
		t.Fatal("response did not finish")
	}

	if c.statsPanel == nil || c.statsPanel.savings == nil || strings.Contains(c.View(), "Savings are available") || c.lastAnswer != "Done" {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.statsPanel != nil {
		t.Fatal("status did not close")
	}
}

func TestMutatingSlashCommandStillBlockedDuringResponse(t *testing.T) {
	c := testChat(t)

	_ = c.begin(answering, func(_ context.Context) tea.Msg { return nil })
	defer c.finish()

	c.setInput("/context restore")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.editor.Value() != "/context restore" || c.statsPanel != nil {
		t.Fatal("command ran during response")
	}
}

func TestCommandsDuringResponse(t *testing.T) {
	c := testChat(t)

	_ = c.begin(answering, func(context.Context) tea.Msg { return nil })
	for _, input := range []string{"/help", "/bash", "/search hello"} {
		c.setInput(input)
		c.key(tea.KeyMsg{Type: tea.KeyEnter})

		if c.cancel == nil {
			t.Fatalf("%s stopped the response", input)
		}

		if input == "/search hello" && c.picker != "search" {
			t.Fatal("search did not open")
		}
	}

	c.picker = ""
	c.setInput("/reasoning high")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.nextEffort == nil || *c.nextEffort != "high" || c.agent.Effort() != "" {
		t.Fatal("reasoning changed before response finished")
	}

	c.setInput("/q")

	if cmd := c.key(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil || !c.quitAfterTurn || c.cancel == nil {
		t.Fatal("exit did not wait")
	}

	c.setInput("/q")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.quitAfterTurn {
		t.Fatal("exit was not cancelled")
	}

	c.Update(result{answer: "done"})

	if c.agent.Effort() != "high" || c.nextEffort != nil || c.lastAnswer != "done" {
		t.Fatal("reasoning not applied after response")
	}
}

func TestQuitAfterResponsePreservesPendingQueue(t *testing.T) {
	c := testChat(t)
	_ = c.begin(answering, func(context.Context) tea.Msg { return nil })
	c.queue = append(c.queue, c.newQueued("next task"))
	c.setInput("/q")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	_, cmd := c.Update(result{answer: "done"})
	if cmd == nil {
		t.Fatal("missing quit command")
	}

	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("did not quit")
	}

	if c.lastAnswer != "done" || len(c.queue) != 1 || c.cancel != nil {
		t.Fatal("response or queued task lost")
	}

	c.recoverPending()

	if c.editor.Value() != "next task" {
		t.Fatal(c.editor.Value())
	}
}
