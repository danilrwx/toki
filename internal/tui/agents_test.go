// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"fmt"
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
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"`+strings.Repeat("agent line\\n\\n", 40)+`agent output"},"finish_reason":"stop"}]}`)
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

	if len(c.taskList(false)) != 0 || len(c.taskList(true)) != 1 {
		t.Fatal("agents must not appear in /jobs")
	}

	c.setInput("/agents")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	c.setInput("keep this draft")
	c.view.MouseWheelEnabled = true
	c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, Y: 1})

	screen := ansi.Strip(c.View())
	if !strings.Contains(screen, "agent output") || !strings.Contains(screen, "Ctrl+F/B Page") || strings.Contains(screen, "Read only") || strings.Contains(screen, "keep this draft") {
		t.Fatal(screen)
	}

	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})

	if offset := c.taskPanel.offset; offset != max(1, c.view.MouseWheelDelta) {
		t.Fatalf("mouse wheel did not scroll agent chat: %d", offset)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlN})

	if offset := c.taskPanel.offset; offset != max(1, c.view.MouseWheelDelta)-1 {
		t.Fatalf("Ctrl+N did not scroll one line: %d", offset)
	}

	var copied string

	c.copyText = func(text string) error { copied = text; return nil }
	c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 0, Y: 0})
	_, copyCmd := c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease, X: c.width - 1, Y: 2})

	if copyCmd == nil {
		t.Fatal("mouse selection did not produce a copy command")
	}

	_ = copyCmd()

	if !strings.Contains(copied, "agent line") || c.editor.Value() != "keep this draft" {
		t.Fatalf("selection copied %q or changed the main draft", copied)
	}

	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.taskPanel == nil || c.taskPanel.detail {
		t.Fatal("Enter must return to the agent list")
	}

	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	panel := c.taskPanel
	panel.offset = 2
	parentOffset := c.view.YOffset
	c.Update(tea.KeyMsg{Type: tea.KeyLeft, Alt: true})

	if c.taskPanel != nil || c.editor.Value() != "keep this draft" || c.view.YOffset != parentOffset {
		t.Fatal("Alt+Left from the first agent must return to the parent chat")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyRight, Alt: true})

	if c.taskPanel != nil {
		t.Fatal("Alt+Right must keep word navigation while editing a draft")
	}

	c.setInput("")
	c.Update(tea.KeyMsg{Type: tea.KeyRight, Alt: true})

	if c.taskPanel == nil || c.taskPanel.selected != panel.selected || c.taskPanel.offset != 2 {
		t.Fatal("Alt+Right must reopen the first agent at its previous offset")
	}

	if !strings.Contains(ansi.Strip(c.View()), "Esc Main chat") {
		t.Fatal("agent chat opened by Alt must advertise return to the main chat")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if c.taskPanel != nil {
		t.Fatal("Esc from an agent opened by Alt must return directly to the main chat")
	}

	c.setInput("/agents")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.setInput("keep this draft")
	c.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if c.taskPanel == nil || c.taskPanel.detail || c.taskPanel.selected != panel.selected {
		t.Fatal("Esc must return to the agent list with its selection")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if c.taskPanel != nil || c.editor.Value() != "keep this draft" {
		t.Fatal("Esc from the list must return to the parent chat with its draft")
	}

	_, cmd := c.Update(childWake{a.Children()})
	if c.cancel == nil || cmd == nil {
		t.Fatal("no automatic delivery")
	}
	defer c.finish()

	c.Update(firstWorkResult(cmd))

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

func TestChildTranscriptUsesChatRenderer(t *testing.T) {
	c := testChat(t)
	c.taskPanel = &taskPanel{tools: 1}

	job := agent.ChildInfo{Task: "Check version", Model: "demo"}
	entries := []agent.Entry{
		{Kind: agent.UserEntry, Text: job.Task},
		{Kind: agent.CommandEntry, Text: "go version"},
		{Kind: agent.ResultEntry, Text: "exit 0\ngo version demo", Arguments: `{"command":"go version"}`},
		{Kind: agent.ResultEntry, Text: "found", Finished: &agent.ToolFinished{Name: "tool_search"}},
		{Kind: agent.AnswerEntry, Text: "Version confirmed."},
	}

	text := ansi.Strip(c.childHistory(job, entries, 70, 20).content)
	for _, want := range []string{"Check version", "Bash", "$ go version", "Lookup", "Version confirmed."} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}

	if strings.Count(text, job.Task) != 1 || strings.Contains(text, `"command"`) {
		t.Fatal(text)
	}
}

func TestAgentChatUsesNormalChatLayoutWithoutInput(t *testing.T) {
	c := testChat(t)
	c.setInput("must not appear")

	for _, size := range [][2]int{{80, 24}, {40, 12}, {12, 5}} {
		c.width, c.height = size[0], size[1]
		_, page := c.taskDetailSize(true)
		history := c.childHistory(agent.ChildInfo{}, []agent.Entry{{Kind: agent.AnswerEntry, Text: "reply"}}, c.width, page)
		rows := strings.Split(c.chatScreen(history, true), "\n")
		want := strings.TrimRight(strings.Split(history.content, "\n")[0], " ")

		if len(rows) != c.height || strings.TrimRight(rows[0], " ") != want || strings.Contains(strings.Join(rows, "\n"), "must not appear") {
			t.Fatalf("%v: %q", size, rows)
		}

		if c.statusRows() > 0 && rows[len(rows)-1] != c.status() {
			t.Fatalf("%v: missing normal status line: %q", size, rows)
		}

		for _, line := range rows {
			if ansi.StringWidth(line) > c.width {
				t.Fatalf("%v: line too wide: %q", size, line)
			}
		}
	}
}

// Use Bubble Tea's real input decoder, not an already-decoded KeyEsc.
func TestOneEscapeReturnsToAgentList(t *testing.T) {
	for _, input := range []string{"\x1b", "\x1b[27u", "\x1b[27;1u", "\x1b[27;1:1u", "\x1b[27;1;27~"} {
		t.Run(fmt.Sprintf("%q", input), func(t *testing.T) {
			c := testChat(t)
			c.setInput("preserved draft")
			c.taskPanel = &taskPanel{agents: true, detail: true, selected: -1, positions: make(map[int]int)}

			reader, writer := io.Pipe()
			defer func() { _ = reader.Close() }()
			defer func() { _ = writer.Close() }()

			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()

			seen := make(chan bool, 1)
			p := tea.NewProgram(c, tea.WithContext(ctx), tea.WithInput(reader), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler(), tea.WithFilter(func(model tea.Model, msg tea.Msg) tea.Msg {
				if key, ok := msg.(tea.KeyMsg); ok && key.Type == tea.KeyCtrlG {
					panel := model.(*chat).taskPanel
					seen <- panel != nil && !panel.detail

					return tea.Quit()
				}

				return msg
			}))

			go func() {
				_, _ = writer.Write([]byte(input))
				_, _ = writer.Write([]byte("\x07"))
			}()

			if _, err := p.Run(); err != nil {
				t.Fatal(err)
			}

			if !<-seen || c.editor.Value() != "preserved draft" {
				t.Fatal("one escape did not return to the agent list")
			}
		})
	}
}
