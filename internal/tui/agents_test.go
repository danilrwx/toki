// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
)

func TestAgentAssignments(t *testing.T) {
	c := testChat(t)

	c.cfg.Agents = agent.DefaultDelegation()
	if err := os.WriteFile(c.cfg.Path, []byte("models:\n  main: {id: model-primary, url: 'https://example.test'}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	key := func(k tea.KeyType) { c.key(tea.KeyMsg{Type: k}) }

	c.setInput("/model main")
	key(tea.KeyCtrlA)
	key(tea.KeySpace)
	key(tea.KeyEsc)

	if c.routes != nil || c.cfg.Agents.Light.Model != "" {
		t.Fatal("cancelled assignment persisted")
	}

	key(tea.KeyCtrlA)
	key(tea.KeySpace)
	key(tea.KeyLeft)
	key(tea.KeyDown)
	key(tea.KeySpace)
	key(tea.KeyRight)
	key(tea.KeyRight)
	key(tea.KeyCtrlS)

	cfg, err := (config.Paths{}).Inspect(c.cfg.Path)
	if err != nil || cfg.Agents.Light.Model != "main" || cfg.Agents.Light.Reasoning != "high" || cfg.Agents.Medium.Reasoning != "low" || !strings.Contains(ansi.Strip(c.View()), "L M") {
		t.Fatal(err, c.View())
	}

	for _, arg := range []string{"agent_enabled", "agent_background", "agent_max_parallel 2", "agent_context fresh", "agent_timeout 5m"} {
		c.setInput(settingsPrefix + arg)
		key(tea.KeyEnter)
	}

	cfg, err = (config.Paths{}).Inspect(c.cfg.Path)

	d := cfg.Agents
	if err != nil || d.Enabled || d.Background || d.Parallel != 2 || d.Context != "fresh" || d.Timeout != 5*time.Minute || d.Medium.Model != "main" {
		t.Fatal(err, d)
	}
}

func TestAgentNotificationWithoutBashTasks(t *testing.T) {
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)

		body := string(raw)
		switch {
		case strings.Contains(body, `"content":"background task"`):
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"agent output"},"finish_reason":"stop"}]}`)
			return
		case calls.Add(1) == 1:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"one","type":"function","function":{"name":"agent","arguments":"{\"task\":\"background task\",\"background\":true}"}}]},"finish_reason":"tool_calls"}]}`)
			return
		case calls.Load() == 3 && !strings.Contains(body, "agent output"):
			t.Error("result missing")
		}

		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()

	home := t.TempDir()

	s, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	a, err := s.Start(agent.Model{ID: "mock", URL: srv.URL, NoAuth: true}, "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	c := testChat(t)
	c.cfg.Agents = agent.DefaultDelegation()
	c.cfg.UI.BackgroundTasks = new(false)
	c.open(a)

	if _, err := a.Turn(t.Context(), "test"); err != nil {
		t.Fatal(err)
	}

	select {
	case <-a.Children().Wake():
	case <-time.After(3 * time.Second):
		t.Fatal("no agent event")
	}

	c.setInput("keep this draft")
	c.openTasks()
	c.taskKey("enter")

	if !strings.Contains(c.View(), "agent output") {
		t.Fatal(c.View())
	}

	c.taskKey("esc")
	c.taskKey("esc")

	_, cmd := c.Update(childWake{a.Children()})
	if c.cancel == nil || cmd == nil {
		t.Fatal("no automatic delivery")
	}
	defer c.finish()

	batch := cmd().(tea.BatchMsg)
	work := batch[0]().(tea.BatchMsg)
	c.Update(work[0]())

	if len(a.ChildEvents()) != 0 || c.editor.Value() != "keep this draft" || calls.Load() != 3 {
		t.Fatal(c.View())
	}
}

func TestAgentSettingsPicker(t *testing.T) {
	c := testChat(t)

	c.cfg.Agents = agent.DefaultDelegation()
	for _, name := range []string{"agent_enabled", "agent_background", "agent_routes", "agent_context", "agent_max_parallel", "agent_max_per_turn", "agent_max_requests", "agent_max_result_tokens", "agent_max_fork_tokens", "agent_timeout", "agent_max_cost_usd"} {
		c.setInput(settingsPrefix + name)

		if !strings.Contains(ansi.Strip(c.View()), settingLabels[name]) {
			t.Fatal(name, c.View())
		}

		if options, ok := agentOptions[name]; ok {
			c.setInput(settingsPrefix + name + " ")

			values := strings.Fields(options)
			if len(c.menu) != len(values) {
				t.Fatal(name, c.menu)
			}

			for _, v := range values {
				if !slices.ContainsFunc(c.menu, func(item choice) bool { return item.value == settingsPrefix+name+" "+v }) {
					t.Fatal(name, v, c.menu)
				}
			}
		}
	}
}
