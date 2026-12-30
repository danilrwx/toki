// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
)

func TestJobsAndMonitorsKeepLiveUIResponsive(t *testing.T) {
	var calls atomic.Int32

	release := make(chan struct{})
	followup := make(chan struct{}, 1)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"job","type":"function","function":{"name":"background","arguments":"{\"action\":\"start\",\"command\":\"echo job-output; sleep 30\"}"}},{"id":"monitor","type":"function","function":{"name":"background","arguments":"{\"action\":\"monitor\",\"command\":\"while :; do echo heartbeat; sleep .01; done\",\"match\":\"heartbeat\"}"}}]},"finish_reason":"tool_calls"}]}`)
		case 2:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"launched"},"finish_reason":"stop"}]}`)
		default:
			select {
			case followup <- struct{}{}:
			default:
			}

			select {
			case <-r.Context().Done():
			case <-release:
			}
		}
	}))
	defer server.Close()
	defer close(release)

	home := t.TempDir()

	s, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()

	c := testChat(t)
	c.ctx = ctx
	c.initial = "start test jobs"

	var p *tea.Program

	a, err := s.Start(agent.Model{ID: "test", URL: server.URL, NoAuth: true}, "test", func(e agent.ToolEvent) { p.Send(e) }, "")
	if err != nil {
		t.Fatal(err)
	}

	c.cfg.Autonomy.Mode = "normal"
	c.open(a)

	c.tasks = a.EnableTasks()
	defer c.tasks.Close()
	defer c.finish()

	checked, sent := false, false
	p = tea.NewProgram(c, tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignalHandler(), tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		if _, ok := msg.(taskWake); ok && c.lastAnswer == "launched" && !sent {
			sent = true

			go func() {
				select {
				case <-followup:
				case <-ctx.Done():
					return
				}

				p.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/jobs")})
				p.Send(tea.KeyMsg{Type: tea.KeyEnter})
				p.Send(tea.KeyMsg{Type: tea.KeyDown})
				p.Send(tea.KeyMsg{Type: tea.KeyEnter})
				p.Send(tea.KeyMsg{Type: tea.KeyCtrlS})
				p.Send(tea.KeyMsg{Type: tea.KeyEsc})
				p.Send(tea.KeyMsg{Type: tea.KeyEsc})
				p.Send(tea.KeyMsg{Type: tea.KeyF9})
			}()
		}

		if key, ok := msg.(tea.KeyMsg); ok && key.Type == tea.KeyF9 {
			list := c.tasks.List()
			checked = c.taskPanel == nil && c.cancel != nil && len(list) == 2 && list[1].Stopped

			return tea.Quit()
		}

		return msg
	}))
	c.onToolFinished = func(e agent.ToolFinished) { p.Send(e) }

	if _, err := p.Run(); err != nil || !checked {
		t.Fatalf("jobs UI did not complete input sequence: %v (checked: %t)", err, checked)
	}
}
