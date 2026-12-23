// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
)

func TestBackgroundNotification(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)

		switch calls.Add(1) {
		case 1:
			if !strings.Contains(body, `"name":"background"`) {
				t.Error("missing background tool")
			}

			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"job","type":"function","function":{"name":"background","arguments":"{\"action\":\"start\",\"command\":\"echo LOCAL$((2+3)); exit 7\"}"}}]},"finish_reason":"tool_calls"}]}`)

			return
		case 3:
			if strings.Contains(body, "LOCAL5") || !strings.Contains(body, "ended · exit 7") {
				t.Error("wrong completion notice")
			}
		}

		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	home := t.TempDir()

	s, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	a, err := s.Start(agent.Model{ID: "test", URL: server.URL, NoAuth: true}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	c := testChat(t)
	c.open(a)

	c.tasks = a.EnableTasks()
	defer c.tasks.Close()

	if _, err := a.Turn(t.Context(), "run a background test"); err != nil {
		t.Fatal(err)
	}

	select {
	case <-c.tasks.Wake():
	case <-time.After(3 * time.Second):
		t.Fatal("missing completion")
	}

	c.setInput("draft")
	c.openTasks()
	c.taskKey("enter")

	if !strings.Contains(c.View(), "LOCAL5") || calls.Load() != 2 {
		t.Fatal(c.View())
	}

	c.taskKey("esc")
	c.taskKey("esc")
	c.taskListening = c.tasks

	_, cmd := c.Update(taskWake{c.tasks})
	if cmd == nil || c.cancel == nil {
		t.Fatal("not delivered")
	}
	defer c.finish()

	batch := cmd().(tea.BatchMsg)
	work := batch[0]().(tea.BatchMsg)
	msg := work[0]()
	c.Update(msg)

	if calls.Load() != 3 || c.editor.Value() != "draft" || c.lastAnswer != "ok" {
		t.Fatal(calls.Load(), c.editor.Value(), c.lastAnswer)
	}

	previous := c.tasks

	c.resetTasks(c.agent)
	defer c.tasks.Close()

	c.Update(taskWake{previous})

	if c.taskReady || len(c.tasks.List()) != 0 || c.cancel != nil {
		t.Fatal("event crossed a session boundary")
	}
}

func TestBackgroundTasksToggle(t *testing.T) {
	c := testChat(t)

	c.resetTasks(c.agent)
	defer c.agent.DisableTasks()

	old := c.tasks
	toggle := func() { c.setInput("/settings background_tasks"); c.Update(tea.KeyMsg{Type: tea.KeyEnter}) }
	toggle()

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.BackgroundTasksEnabled() || c.tasks != nil || old == nil {
		t.Fatal("disable", err)
	}

	c.Update(taskWake{old})
	c.setInput("/tasks")

	if c.taskReady || len(c.menu) > 0 {
		t.Fatal("disabled tasks still active", c.menu)
	}

	toggle()

	saved, err = c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !saved.BackgroundTasksEnabled() || c.tasks == nil || c.tasks == old {
		t.Fatal("enable", err)
	}
}

func TestBackgroundToolLabel(t *testing.T) {
	c := testChat(t)
	c.recordTool("background", true)
	c.recordTool("mcp__demo__background", true)

	for _, expanded := range []bool{false, true} {
		block := toolBlock(c.thread, 90, expanded, false, true, c.appearance)

		text := strings.Join(strings.Fields(ansi.Strip(block)), " ")
		if !strings.Contains(text, "Monitor") || strings.Contains(text, "Bash background") || strings.Contains(text, "MCP background") || !expanded && !strings.Contains(text, "Demo background") {
			t.Fatal(text)
		}
	}
}
