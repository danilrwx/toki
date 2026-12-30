// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"job","type":"function","function":{"name":"background","arguments":"{\"action\":\"start\",\"command\":\"seq 120; echo LOCAL$((2+3)); exit 7\"}"}}]},"finish_reason":"tool_calls"}]}`)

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
	c.cfg.Autonomy.Mode = "normal"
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

	_ = c.begin(answering, func(context.Context) tea.Msg { return nil })
	defer c.finish()

	c.setInput("/jobs")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.taskPanel == nil || c.cancel == nil || c.editor.Value() != "" {
		t.Fatal("/jobs did not open during the response", c.View())
	}

	if !c.taskPanel.detail || !strings.Contains(c.View(), "LOCAL5") || calls.Load() != 2 {
		t.Fatal(c.View())
	}

	_, page := panelSize(c.width, c.height)
	page = max(1, page-1)

	for _, tc := range []struct {
		key  tea.KeyType
		want int
	}{
		{tea.KeyCtrlU, (page + 1) / 2},
		{tea.KeyCtrlB, (page+1)/2 + page},
		{tea.KeyCtrlF, (page + 1) / 2},
		{tea.KeyCtrlD, 0},
		{tea.KeyCtrlF, 0},
	} {
		c.key(tea.KeyMsg{Type: tc.key})

		if c.taskPanel.offset != tc.want || c.cancel == nil {
			t.Fatalf("%v: offset %d, want %d", tc.key, c.taskPanel.offset, tc.want)
		}
	}

	for range 200 {
		c.key(tea.KeyMsg{Type: tea.KeyCtrlB})
	}

	if view := ansi.Strip(c.View()); !strings.Contains(view, "Job 1 · Exit 7") || !strings.Contains(view, "Output · lines 1–") {
		t.Fatal(view)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if c.cancel == nil || c.taskPanel != nil {
		t.Fatal("closing /jobs interrupted the response or left the panel open")
	}

	c.finish()
	c.setInput("draft")
	c.taskListening = c.tasks

	_, cmd := c.Update(taskWake{c.tasks})
	if cmd == nil || c.cancel == nil {
		t.Fatal("not delivered")
	}
	defer c.finish()

	c.Update(firstWorkResult(cmd))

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
	c.setInput("/jobs")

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

func TestTasksDuringResponseWithoutJobs(t *testing.T) {
	c := testChat(t)

	_ = c.begin(answering, func(context.Context) tea.Msg { return nil })
	defer c.finish()

	before := len(c.thread)
	for range 2 {
		c.setInput("/jobs")
		c.key(tea.KeyMsg{Type: tea.KeyEnter})

		if len(c.thread) != before || c.toast == nil || c.toast.text != "No background jobs" || c.cancel == nil {
			t.Fatal(c.View())
		}
	}
}

func TestJobsAndAgentsReplaceTasks(t *testing.T) {
	c := testChat(t)
	for _, name := range []string{"/jobs", "/agents"} {
		c.setInput(name)

		if len(c.menu) == 0 || c.menu[0].value != name {
			t.Fatalf("missing %s in command menu", name)
		}
	}

	c.setInput("/tasks")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.taskPanel != nil || !strings.Contains(c.content, "Unknown command") {
		t.Fatal("/tasks must not be an alias", c.View())
	}
}

func TestAgentSwitchRestoresScrollPosition(t *testing.T) {
	p := taskPanel{selected: -1, offset: 7, positions: make(map[int]int)}
	p.switchAgent(-2)

	if p.selected != -2 || p.offset != 0 {
		t.Fatal(p)
	}

	p.offset = 4
	p.switchAgent(-1)

	if p.selected != -1 || p.offset != 7 || p.positions[-2] != 4 {
		t.Fatal(p)
	}
}

// The work is first; pulse commands may be batched with it.
func firstWorkResult(cmd tea.Cmd) tea.Msg {
	msg := cmd()
	for {
		batch, ok := msg.(tea.BatchMsg)
		if !ok {
			return msg
		}

		msg = batch[0]()
	}
}

func TestAdjacentAgentSkipsFinishedChats(t *testing.T) {
	list := []agent.TaskInfo{
		{ID: -1, Ended: time.Unix(1, 0)},
		{ID: -2},
		{ID: -3, Stopped: true},
		{ID: -4, Failed: true},
		{ID: -5},
	}

	for _, tc := range []struct{ current, step, want int }{
		{0, 1, -2},
		{0, -1, -5},
		{-2, 1, -5},
		{-2, -1, 0},
		{-5, 1, 0},
		{-5, -1, -2},
		{-3, 1, -5},
		{-3, -1, -2},
		{-1, -1, 0},
	} {
		if got := adjacentAgent(list, tc.current, tc.step); got != tc.want {
			t.Errorf("from %d, step %d: got %d, want %d", tc.current, tc.step, got, tc.want)
		}
	}
}

func TestActivityCounters(t *testing.T) {
	c := testChat(t)
	if c.activityRows() != 0 {
		t.Fatal("idle activity row")
	}

	c.runningWork = workCounts{agents: 2, jobs: 1, monitors: 3}
	check := func(want string) {
		t.Helper()

		line, _ := c.activityLine(-1)
		line = ansi.Strip(line)

		box := c.inputSurface()
		if !strings.HasSuffix(line, want) || ansi.StringWidth(line) != box.Width-box.Left-box.Right || c.activityRows() != 1 {
			t.Fatal(line)
		}

		for _, kind := range []workKind{workAgents, workJobs, workMonitors} {
			at := strings.Index(line, string(kind))
			if at < 0 {
				at = strings.Index(line, string(kind[:1])+":")
			}

			if at < 0 {
				t.Fatal(line, kind)
			}

			if _, hit := c.activityLine(box.Left + ansi.StringWidth(line[:at])); hit != kind {
				t.Fatal(line, kind, hit)
			}
		}
	}
	check("Agents 2 · Jobs 1 · Monitors 3")

	c.cancel = func() {}
	c.operation = answering
	c.started = time.Now()

	check("Agents 2 · Jobs 1 · Monitors 3")

	c.width = 28

	check("A:2 J:1 M:3")

	c.cancel = nil

	c.runningWork = workCounts{monitors: 1}
	if line, _ := c.activityLine(-1); !strings.HasSuffix(ansi.Strip(line), "Monitors 1") {
		t.Fatal(line)
	}
}

func TestClickRunningMonitor(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"job","type":"function","function":{"name":"background","arguments":"{\"action\":\"start\",\"command\":\"sleep 30\"}"}},{"id":"watch","type":"function","function":{"name":"background","arguments":"{\"action\":\"monitor\",\"command\":\"sleep 30\",\"match\":\"ready\"}"}}]},"finish_reason":"tool_calls"}]}`)
			return
		}

		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	c := localChat(t)
	c.agent.SetAutonomy(agent.Autonomy{Mode: "normal"})

	if err := c.agent.ApproveConnection("main", agent.Model{ID: "test", URL: server.URL, NoAuth: true}); err != nil {
		t.Fatal(err)
	}

	c.resetTasks(c.agent)
	defer c.agent.DisableTasks()

	if _, err := c.agent.Turn(t.Context(), "run job and monitor"); err != nil {
		t.Fatal(err)
	}

	c.view.MouseWheelEnabled = true
	c.setInput("keep draft")
	c.layout()

	screen := ansi.Strip(c.View())
	if !strings.Contains(screen, "Jobs 1 · Monitors 1") {
		t.Fatal(screen)
	}

	for y, line := range strings.Split(screen, "\n") {
		if x := strings.Index(line, "Monitors 1"); x >= 0 {
			c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: ansi.StringWidth(line[:x]), Y: y})
			break
		}
	}

	if c.taskPanel == nil || c.taskPanel.selected != 2 || c.taskPanel.agents || c.editor.Value() != "keep draft" {
		t.Fatal(c.View())
	}

	c.taskKey("ctrl+s")
	c.closeWork()
	c.layout()

	if c.runningWork != (workCounts{jobs: 1}) {
		t.Fatal(c.runningWork)
	}

	c.tasks.Stop(1)
	c.layout()

	if c.activityRows() != 0 {
		t.Fatal(c.View())
	}
}

func TestBackgroundOnSteer(t *testing.T) {
	home := t.TempDir()

	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)

		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"long","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo run >> started; echo progress; while [ ! -f release ]; do sleep .02; done; exit 7\"}"}},{"id":"stale","type":"function","function":{"name":"bash","arguments":"{\"command\":\"touch stale\"}"}}]},"finish_reason":"tool_calls"}]}`)
			return
		}

		var req struct {
			Messages []struct {
				Role    string
				ID      string `json:"tool_call_id"`
				Content json.RawMessage
			}
		}
		if err := json.Unmarshal(raw, &req); err != nil || len(req.Messages) < 3 {
			t.Error("invalid request", err)
		} else {
			m := req.Messages[len(req.Messages)-3:]
			if m[0].ID != "long" || !strings.Contains(string(m[0].Content), "Background task 1") || m[1].ID != "stale" || !strings.Contains(string(m[1].Content), "Skipped:") || m[2].Role != "user" || !strings.Contains(string(m[2].Content), "report progress") {
				t.Error("invalid tool results or steering order")
			}
		}

		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"still working"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	s, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	a, err := s.Start(agent.Model{ID: "test", URL: server.URL, NoAuth: true}, "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	c := testChat(t)
	c.cfg.Autonomy.Mode = "normal"
	c.open(a)

	c.resetTasks(a)
	defer a.DisableTasks()

	defaults, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !defaults.UI.BackgroundOnSteer {
		t.Fatal("expected Bash to background on steering by default", err)
	}

	c.cfg.UI.BackgroundOnSteer = defaults.UI.BackgroundOnSteer

	c.setInput("/settings background_on_steer")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.UI.BackgroundOnSteer {
		t.Fatal("setting not saved", err)
	}

	cmd := c.runTurn(agent.Input{Text: "run tests"})
	defer c.finish()

	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()

	deadline := time.Now().Add(4 * time.Second)

	for {
		if _, err := os.Stat(filepath.Join(home, "started")); err == nil {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("Bash did not start")
		}

		time.Sleep(time.Millisecond)
	}

	c.setInput("later")
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlQ})

	if len(c.tasks.List()) != 0 || len(c.queue) != 1 {
		t.Fatal("queue detached Bash")
	}

	c.setInput("/steer wait")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(tick{})

	if len(c.tasks.List()) != 0 || c.steer.Len() != 1 {
		t.Fatal("disabled setting did not wait for Bash")
	}

	c.steer.remove(c.steer.snapshot()[0].id)
	c.cfg.UI.BackgroundOnSteer = defaults.UI.BackgroundOnSteer
	c.setInput("report progress")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	select {
	case msg := <-done:
		if r := msg.(result); r.err != nil || r.answer != "still working" {
			t.Fatal(r)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("steering waited for Bash")
	}

	if jobs := c.tasks.List(); len(jobs) != 1 || !jobs[0].Ended.IsZero() || calls.Load() != 2 {
		t.Fatal(jobs)
	}

	if err := os.WriteFile(filepath.Join(home, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	select {
	case <-c.tasks.Wake():
	case <-time.After(4 * time.Second):
		t.Fatal("missing completion")
	}

	started, err := os.ReadFile(filepath.Join(home, "started"))
	if err != nil || string(started) != "run\n" || c.tasks.List()[0].Exit != 7 {
		t.Fatal("job restarted or did not finish normally")
	}

	if _, err := os.Stat(filepath.Join(home, "stale")); !os.IsNotExist(err) {
		t.Fatal("stale call ran")
	}
}
