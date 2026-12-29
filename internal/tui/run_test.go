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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danilrwx/toki/internal/terminal"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
)

func TestFinishJoinsSessionWriter(t *testing.T) {
	c := testChat(t)

	for _, kind := range []operation{answering, refreshingCache, generatingBrief, compacting} {
		started := make(chan struct{})
		done := make(chan struct{})

		cmd := c.begin(kind, func(ctx context.Context) tea.Msg { close(started); <-ctx.Done(); close(done); return nil })
		go cmd()

		<-started
		c.finish()

		select {
		case <-done:
		default:
			t.Fatal("writer still running")
		}

		if c.cancel != nil || c.operation != idle {
			t.Fatal("not idle")
		}
	}

	dropped := c.begin(answering, func(context.Context) tea.Msg { t.Fatal("started after shutdown"); return nil })
	c.finish()
	dropped()
}

func TestEditPreservesAttachments(t *testing.T) {
	c := testChat(t)
	if err := json.Unmarshal([]byte(`{"messages":[{"role":"system"},{"role":"user","content":"look","images":["fixture"]},{"role":"assistant","content":"ok"}]}`), c.agent.Session()); err != nil {
		t.Fatal(err)
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.picker != "" {
		t.Fatal("single escape opened rewind")
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.editor.Value() != "look" || len(c.images) != 1 || c.images[0] != "fixture" {
		t.Fatal("lost image")
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	original, _ := c.agent.Session().Input(1)
	if original.Images[0] != "fixture" {
		t.Fatal("edit mutated original")
	}
}

func TestInjectedQuotaReader(t *testing.T) {
	c := testChat(t)
	c.cfg.Models["main"] = agent.Model{ChatGPT: true}
	c.readLimits = func(context.Context) (agent.Limits, error) {
		return agent.Limits{Weekly: agent.Quota{Remaining: 42, Seen: time.Now()}}, nil
	}
	cmd := c.openStatus("")
	c.Update(cmd())

	if c.codexLimits.Weekly.Remaining != 42 {
		t.Fatal("quota not recorded")
	}
}

func TestInjectedTerminalActions(t *testing.T) {
	c := testChat(t)
	c.paste = func(context.Context) terminal.ClipboardResult { return terminal.ClipboardResult{Text: "draft"} }

	c.edit = func(_ context.Context, s string) tea.Cmd {
		return func() tea.Msg { return editedDraft{text: s + " edited"} }
	}
	for _, k := range []tea.KeyType{tea.KeyCtrlV, tea.KeyCtrlG} {
		cmd := c.key(tea.KeyMsg{Type: k})
		if cmd == nil {
			t.Fatal(k)
		}

		c.Update(cmd())
	}

	if c.editor.Value() != "draft edited" {
		t.Fatal(c.editor.Value())
	}
}

func TestContextCommands(t *testing.T) {
	c := testChat(t)
	c.setInput("/comp")

	if len(c.menu) == 0 || c.menu[0].value != "/compact" {
		t.Fatal("missing /compact completion")
	}

	for _, input := range []string{"/settings budget 64000", "/context restore", "/context auto", "/context summary", "/archive", "/context archive", "/context compact", "/compact"} {
		c.setInput(input)

		if cmd := c.key(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil || c.cancel != nil || c.agent.Session().HasTurns() {
			t.Fatal("local action started a turn", input)
		}

		stats := c.agent.ContextStats()
		if stats.Budget != 64000 || stats.Paused != (input == "/context restore") {
			t.Fatal(input, stats)
		}
	}
}

func TestPromptTimeLabel(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 30, 0, 0, time.FixedZone("local", 7200))
	for at, want := range map[time.Time]string{{}: "", now: "12:30 · now · ", now.Add(-2 * time.Minute).UTC(): "12:28 · 2m ago · ", now.Add(-3 * time.Hour): "09:30 · 3h ago · ", now.Add(-24 * time.Hour): "31 Dec 2025 12:30 · "} {
		if got := promptTimeLabel(at, now); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestReturnRecapIsLocalAndOncePerReply(t *testing.T) {
	c := testChat(t)

	s := c.agent.Session()
	if err := json.Unmarshal([]byte(`{"messages":[{"role":"system"},{"role":"user","content":"inspect"},{"role":"assistant","content":"all done"}]}`), s); err != nil {
		t.Fatal(err)
	}

	c.showHistory()

	now := time.Now()
	c.lastActive = now.Add(-29 * time.Minute)
	c.returnToChat(now)

	if c.recapShown {
		t.Fatal("too early")
	}

	c.setInput("work in progress")
	c.returnToChat(now.Add(time.Hour))

	if c.recapShown || c.editor.Value() != "work in progress" {
		t.Fatal("interrupted draft")
	}

	c.setInput("")
	c.returnToChat(now.Add(2 * time.Hour))
	c.returnToChat(now.Add(4 * time.Hour))

	if !c.recapShown || strings.Count(c.content, "Recap ·") != 1 || !strings.Contains(c.content, "Task    inspect") || !strings.Contains(c.content, "Answer  all done") || s.MessageCount() != 3 || c.lastAnswer != "all done" {
		t.Fatal(c.content)
	}
}

func TestActivityStar(t *testing.T) {
	for i, want := range []string{"·", "✧", "✦", "✶", "✦", "✧", "·"} {
		if got := activityStar(time.Duration(i) * 250 * time.Millisecond); got != want || ansi.StringWidth(got) != 1 {
			t.Fatalf("frame %d: %s", i, got)
		}
	}
}

func TestActivityWords(t *testing.T) {
	start := time.Unix(1, 0)

	first := activityWord(start, 0)
	if first != activityWord(start, 8*time.Second-time.Nanosecond) || first == activityWord(start, 8*time.Second) {
		t.Fatal("wrong activity rotation")
	}

	c := testChat(t)

	_ = c.send("work")
	defer c.finish()

	c.Update(agent.ToolEvent{Name: "bash", Command: "cat main.go"})
	c.stream.append("hello")
	c.Update(tick{})

	if label := c.activityLabel(); !strings.Contains(label, activityWord(c.started, time.Since(c.started))+"…") || strings.Contains(label, "Bash") {
		t.Fatal(label)
	}

	c.stopping = true
	if !strings.Contains(c.activityLabel(), "Stopping") {
		t.Fatal("missing stop state")
	}
}

func TestRetryAndTemporaryNotices(t *testing.T) {
	c := testChat(t)
	c.showNotice("first")
	first := c.toast
	c.showNotice("second")
	c.Update(first)

	if !strings.Contains(c.View(), "second") || len(c.thread) != 0 {
		t.Fatal(c.View())
	}

	c.Update(c.toast)

	if c.toast != nil {
		t.Fatal(c.View())
	}

	_ = c.send("work")
	defer c.finish()

	c.Update(agent.RetryWait{Status: 429, Attempt: 2, Until: time.Now().Add(time.Minute)})

	if !strings.Contains(c.View(), "HTTP 429 · Retry") || !strings.Contains(c.View(), "2/3") {
		t.Fatal(c.View())
	}
}

func TestLateCancellationPreservesCommittedAnswer(t *testing.T) {
	c := testChat(t)

	cmd := c.startAnswer(func(context.Context, func() []agent.Input, func(string)) (string, error) {
		c.cancel()
		return "saved", nil
	})
	defer c.finish()

	m := cmd().(result)
	if m.err != nil || m.answer != "saved" {
		t.Fatal(m.answer, m.err)
	}
}

func TestDroppedTurnIsNotOwnedByPreviousRetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) }))
	defer srv.Close()

	c := testChat(t)
	c.agent = agent.New(agent.Model{ID: "fixture", URL: srv.URL, NoAuth: true}, nil, "")

	c.agent.Session().Alias = "main"
	if _, err := c.agent.Turn(t.Context(), "previous"); err == nil || !c.agent.CanRetry() {
		t.Fatal(err)
	}

	c.setInput("next")

	if c.key(tea.KeyMsg{Type: tea.KeyEnter}) == nil {
		t.Fatal("not submitted")
	}

	c.finish()
	c.recoverPending()

	if c.editor.Value() != "next" {
		t.Fatal("previous retry swallowed next message")
	}
}

func TestDraftDuringSideOperations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   operation
		result tea.Msg
	}{
		{"bash", runningShell, &shellResult{private: true}},
		{"aside", askingAside, asideResult{answer: "answer"}},
		{"summary", compacting, summaryResult{}},
		{"handoff", generatingBrief, handoffResult{goal: "next", err: context.Canceled}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, cancel := range []bool{false, true} {
				c := testChat(t)
				cmd := c.begin(tc.kind, func(ctx context.Context) tea.Msg {
					if cancel != (ctx.Err() != nil) {
						t.Error("unexpected cancellation")
					}

					return tc.result
				})
				c.shell, _ = tc.result.(*shellResult)
				key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }

				c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("тест!")})
				key(tea.KeyBackspace)
				key(tea.KeyCtrlJ)

				paste := strings.Repeat("long", 400)
				c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(paste), Paste: true})
				key(tea.KeyCtrlV)
				c.Update(terminal.ClipboardResult{Image: "fixture"})

				for _, k := range []tea.KeyType{tea.KeyEnter, tea.KeyCtrlQ} {
					key(k)
				}

				if c.operation != tc.kind || len(c.queue) != 0 || c.steer.Len() != 0 || len(c.history) != 0 {
					t.Fatal("submitted during operation")
				}

				if cancel {
					key(tea.KeyEsc)
				}

				c.Update(cmd())

				got := c.currentInput()
				if c.cancel != nil || got.Text != "тест\n"+paste || len(got.Images) != 1 || got.Images[0] != "fixture" {
					t.Fatal("draft lost", c.View())
				}
			}
		})
	}
}

func TestOperationActivity(t *testing.T) {
	c := testChat(t)
	for kind, label := range map[operation]string{
		generatingBrief: "Handoff", compacting: "Summarizing context", askingAside: "Side question", refreshingCache: "Cache refresh", runningShell: "Local Bash",
	} {
		c.operation = kind
		for i, star := range []string{"·", "✧", "✦"} {
			got := ansi.Strip(c.activityLabelAt(time.Duration(i) * 250 * time.Millisecond))
			if got != star+" "+label+" · Esc cancel" {
				t.Fatal(got)
			}
		}
	}

	c.appearance.Static = true
	if got := ansi.Strip(c.activityLabelAt(0)); !strings.HasPrefix(got, "✦ ") {
		t.Fatal(got)
	}

	c.appearance.Emoji = true

	c.width = 12
	if got := ansi.Strip(c.activityLabelAt(0)); !strings.HasPrefix(got, "🤔 ") || ansi.StringWidth(got) > c.width {
		t.Fatal(got)
	}
}

func TestHandoffPulse(t *testing.T) {
	c := testChat(t)
	_ = c.begin(generatingBrief, func(context.Context) tea.Msg { return handoffResult{} })

	_, cmd := c.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	defer c.finish()

	if cmd == nil || c.operation != generatingBrief || !c.pulsePending {
		t.Fatal("handoff did not schedule animation")
	}

	if c.schedulePulse() != nil {
		t.Fatal("duplicate pulse")
	}

	if _, next := c.Update(tick{}); next == nil || !c.pulsePending {
		t.Fatal("pulse did not repeat")
	}

	c.Update(handoffResult{err: context.Canceled})
	c.Update(tick{})

	if c.pulsePending {
		t.Fatal("pulse continued after cancellation")
	}
}
