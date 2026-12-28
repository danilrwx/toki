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
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
)

func TestPromptSearch(t *testing.T) {
	c := testChat(t)
	c.historyLoaded = true
	c.history = []agent.Input{{Text: "one"}, {Text: "second"}, {Text: "third"}}
	c.pos = len(c.history)
	c.setInput("draft")
	c.key(tea.KeyMsg{Type: tea.KeyCtrlR})
	c.setInput("scnd")

	if len(c.menu) != 1 || !strings.Contains(c.View(), "second") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.editor.Value() != "draft" {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyCtrlR})
	c.setInput("scnd")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.editor.Value() != "second" || c.cancel != nil {
		t.Fatal(c.View())
	}
}

func TestQueueOrder(t *testing.T) {
	c := testChat(t)

	_ = c.send("start")
	defer c.cancel()

	c.setInput("first")
	c.key(tea.KeyMsg{Type: tea.KeyCtrlQ})
	c.setInput("/queue second")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.steer.Len() != 0 || len(c.queue) != 2 || !strings.Contains(c.View(), "Queued: first") {
		t.Fatal(c.View())
	}

	c.setInput("steer")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	c.cancel()

	if c.continueWork(true) == nil || len(c.queue) != 2 || c.steer.Len() != 0 {
		t.Fatal("lost steering")
	}

	c.cancel()

	if c.continueWork(true) == nil || len(c.queue) != 1 || c.history[len(c.history)-1].Text != "first" {
		t.Fatal("not FIFO")
	}

	c.cancel()

	if c.continueWork(false) != nil || c.editor.Value() != "second" || len(c.queue) != 0 {
		t.Fatal("queued after error")
	}
}

func TestEditorFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prompt.md")
	if err := os.WriteFile(path, []byte("тест\r\nline\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	msg := readDraft(path, nil)
	if msg.err != nil || msg.text != "тест\nline" {
		t.Fatal(msg)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("temporary draft left behind")
	}
}

func TestPromptRecallKeepsAttachmentsSeparate(t *testing.T) {
	c := testChat(t)
	c.historyLoaded = true
	c.history = []agent.Input{{Text: strings.Repeat("sample", 250), Images: []string{"older"}}, {Text: "last", Images: []string{"latest"}}}
	c.pos = len(c.history)
	c.images = []string{"draft"}
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }
	check := func(text, image string) {
		t.Helper()

		input := c.currentInput()
		if input.Text != text || len(input.Images) != 1 || input.Images[0] != image {
			t.Fatal("wrong text or image")
		}
	}

	press(tea.KeyUp)
	check("last", "latest")
	press(tea.KeyUp)
	check(c.history[0].Text, "older")
	press(tea.KeyDown)
	press(tea.KeyDown)
	check("", "draft")
	c.setInput("work in progress")
	press(tea.KeyCtrlR)
	press(tea.KeyEsc)
	check("work in progress", "draft")
	press(tea.KeyCtrlR)
	press(tea.KeyEnter)
	check("last", "latest")
	press(tea.KeyEsc)

	if c.history[1].Images[0] != "latest" {
		t.Fatal("editing aliased history")
	}
}

func TestIndependentSteeringAndQueue(t *testing.T) {
	c := testChat(t)

	_ = c.send("start")
	defer c.cancel()

	send := func(text string, key tea.KeyType) { c.setInput(text); c.Update(tea.KeyMsg{Type: key}) }
	for range 4 {
		send("now", tea.KeyEnter)
		send("later", tea.KeyCtrlQ)
	}

	send("/steer fix", tea.KeyEnter)
	send("/queue test", tea.KeyEnter)

	screen := c.View()
	for _, want := range []string{"• Steering: (+3) now", "• Queued: (+3) later", "• Steering: fix", "• Queued: test\n• Alt+↑"} {
		if !strings.Contains(screen, want) {
			t.Fatal(screen)
		}
	}

	for range 11 {
		send("more", tea.KeyEnter)
	}

	send("last", tea.KeyCtrlQ)

	if c.steer.Len() != 16 || len(c.queue) != 6 || c.queue[5].Text != "last" {
		t.Fatal("steering displaced queue")
	}

	updates := c.steer.Take()
	c.showDelivered()

	if len(updates) != 16 || updates[4].Text != "fix" || len(c.queue) != 6 || c.queue[4].Text != "test" {
		t.Fatal("wrong delivery order")
	}

	for range 10 {
		send("later", tea.KeyCtrlQ)
	}

	send("urgent", tea.KeyEnter)

	if c.steer.Len() != 1 || len(c.queue) != 16 || c.steer.snapshot()[0].Text != "urgent" {
		t.Fatal("queue displaced steering")
	}
}

func TestCtrlEnterInsertsNewline(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  sequence
		op   operation
	}{
		{"idle CSI-u", "?CSI[49 51 59 53 117]?", idle},
		{"answering xterm", "?CSI[50 55 59 53 59 49 51 126]?", answering},
		{"draft only", "?CSI[49 51 59 53 117]?", runningShell},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testChat(t)
			if tc.op != idle {
				_ = c.send("start")
				defer c.cancel()

				c.operation = tc.op
			}

			c.setInput("ab")
			c.Update(tea.KeyMsg{Type: tea.KeyLeft})
			c.Update(tc.key)

			if got := c.editor.Value(); got != "a\nb" || len(c.queue) != 0 || c.steer.Len() != 0 {
				t.Fatalf("draft = %q, queued = %d, steering = %d", got, len(c.queue), c.steer.Len())
			}
		})
	}
}

func TestIdleCtrlEnterSendsDraftWhenEnabled(t *testing.T) {
	c := testChat(t)
	on := true
	c.cfg.UI.QueueCtrlEnter = &on
	c.setInput("next task")

	cmd := c.key(tea.KeyMsg{Type: tea.KeyF20})
	if cmd == nil || c.cancel == nil {
		t.Fatal("idle Ctrl+Enter did not start a turn")
	}
	defer c.cancel()

	if c.submitted == nil || c.submitted.Text != "next task" || c.editor.Value() != "" || len(c.queue) != 0 {
		t.Fatal("idle Ctrl+Enter did not submit the draft directly")
	}
}

func TestQueueShortcutSettings(t *testing.T) {
	c := testChat(t)
	if !c.cfg.QueueCtrlQEnabled() || c.cfg.QueueCtrlEnterEnabled() || c.cfg.QueueAltEnterEnabled() {
		t.Fatal("unexpected default queue shortcuts")
	}

	c.setInput("/settings queue_ctrl_q")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if c.cfg.QueueCtrlQEnabled() {
		t.Fatal("Ctrl+Q setting did not toggle off")
	}

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.QueueCtrlQEnabled() {
		t.Fatal("Ctrl+Q setting was not persisted", err)
	}

	_ = c.send("start")
	defer c.cancel()

	c.setInput("disabled shortcut")
	c.key(tea.KeyMsg{Type: tea.KeyCtrlQ})

	if len(c.queue) != 0 || c.editor.Value() != "disabled shortcut" {
		t.Fatal("disabled Ctrl+Q queued or discarded the draft")
	}

	on := true
	c.cfg.UI.QueueCtrlEnter = &on
	c.key(tea.KeyMsg{Type: tea.KeyF20})

	if len(c.queue) != 1 || c.queue[0].Text != "disabled shortcut" {
		t.Fatal("Ctrl+Enter did not queue the draft")
	}

	c.setInput("draft")
	c.key(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})

	if len(c.queue) != 1 || c.editor.Value() != "draft\n" {
		t.Fatal("default Alt+Enter should insert a newline without queueing")
	}

	c.cfg.UI.QueueAltEnter = &on
	c.setInput("alt enter")
	c.key(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})

	if len(c.queue) != 2 || c.queue[1].Text != "alt enter" {
		t.Fatal("Alt+Enter did not queue the draft")
	}
}
