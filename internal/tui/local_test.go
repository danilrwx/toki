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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
)

func localChat(t *testing.T) *chat {
	t.Helper()
	c := testChat(t)
	home := t.TempDir()

	s, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(s.Close)

	a, err := s.Start(c.cfg.Models["main"], "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	c.open(a)

	return c
}

func TestLocalShellModes(t *testing.T) {
	c := localChat(t)
	s := c.agent.Session()
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	c.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!!printf private-fixture"), Paste: true})

	if c.key(enter) != nil || c.cancel != nil {
		t.Fatal("paste executed without confirmation")
	}

	cmd := c.key(enter)
	if cmd == nil {
		t.Fatal("command not started")
	}

	c.Update(cmd())

	if !strings.Contains(c.content, "private-fixture") || s.Saved() || len(c.history) != 0 {
		t.Fatal("private result persisted or not shown")
	}

	c.setInput("!printf shared-fixture")

	cmd = c.key(enter)
	if cmd == nil {
		t.Fatal("no shell operation")
	}

	c.Update(cmd())

	if !s.Saved() || s.MessageCount() != 2 || c.agent.Usage().Requests != 0 {
		t.Fatal("missing result or provider request")
	}

	c.finishShell(shellResult{command: "read", output: "-----BEGIN PRIVATE KEY-----"})

	if s.MessageCount() != 2 || strings.Contains(c.content, "PRIVATE KEY") {
		t.Fatal("secret leaked")
	}

	c.setInput("!!echo ignored")

	c.begin(answering, func(context.Context) tea.Msg { return nil })
	defer c.finish()

	c.key(enter)
	c.key(tea.KeyMsg{Type: tea.KeyCtrlQ})

	if len(c.queue) > 0 || c.steer.Len() != 0 {
		t.Fatal("shell command queued as prompt")
	}
}

func TestSecretWarning(t *testing.T) {
	const marker = "-----BEGIN OPENSSH PRIVATE KEY-----"

	c := localChat(t)
	input := strings.Repeat("sample ", 201) + marker
	c.setDraft(agent.Input{Text: input})

	enter := tea.KeyMsg{Type: tea.KeyEnter}
	if cmd := c.key(enter); cmd != nil || c.cancel != nil || !strings.Contains(c.content, "Possible secret") || strings.Contains(c.content, marker) {
		t.Fatal("unsafe prompt handling")
	}

	if err := c.saveDraft(); err != nil || c.agent.Session().Saved() {
		t.Fatal("secret saved")
	}

	c.setDraft(agent.Input{Text: input + " changed"})

	if cmd := c.key(enter); cmd != nil {
		t.Fatal("approval reused after edit")
	}

	if cmd := c.key(enter); cmd == nil || c.cancel == nil {
		t.Fatal("explicit confirmation ignored")
	}

	c.finish()

	for _, prefix := range []string{"/steer ", "/queue ", "/btw ", "/handoff ", ""} {
		c := testChat(t)
		c.setInput(prefix + marker)
		c.begin(answering, func(context.Context) tea.Msg { return nil })
		c.key(enter)

		if c.steer.Len() != 0 || len(c.queue) > 0 {
			t.Fatal("secret sent")
		}

		c.finish()
	}
}

func TestDraftRestart(t *testing.T) {
	c := localChat(t)

	s := c.agent.Session()
	if err := c.agent.IncludeLocal("pwd", "sample"); err != nil {
		t.Fatal(err)
	}

	text := strings.Repeat("long draft\n", 200)
	c.setDraft(agent.Input{Text: text, Images: []string{"inline-image"}})
	c.draftDirty = true
	c.Update(idleCheck(time.Now()))
	s.Close()

	next, err := s.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()

	a, err := next.Start(c.cfg.Models["main"], "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	c = testChat(t)
	c.open(a)

	got := c.currentInput()
	if got.Text != text || len(got.Images) != 1 || got.Images[0] != "inline-image" || c.cancel != nil {
		t.Fatal("draft not restored intact")
	}

	if cmd := c.key(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil {
		t.Fatal("send failed")
	}

	c.finish()

	c.recoverPending()

	if err := c.saveDraft(); err != nil {
		t.Fatal(err)
	}

	if draft, err := next.LoadDraft(); err != nil || draft.Text != text || len(draft.Images) != 1 {
		t.Fatal("draft lost before worker started")
	}
}

func TestRecoverQueueWithParkedDraft(t *testing.T) {
	for _, edit := range []bool{false, true} {
		c := localChat(t)

		_ = c.send("start")
		if edit {
			c.setDraft(agent.Input{Text: "edit", Images: []string{"edit-img"}})
			c.enqueue("edit")
		}

		c.enqueue("pending")
		c.setDraft(agent.Input{Text: "prior", Images: []string{"prior-img"}})

		want := "pending\nprior"
		images := 1

		if edit {
			c.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})
			c.Update(tea.KeyMsg{Type: tea.KeyEnter})

			want = "pending\nedit\nprior"
			images = 2
		} else {
			c.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
		}

		c.Update(result{err: context.Canceled})

		if got := c.currentInput(); got.Text != want || len(got.Images) != images {
			t.Fatalf("restored %q with %d images", got.Text, len(got.Images))
		}

		c.Update(tea.KeyMsg{Type: tea.KeyCtrlD})

		if err := c.saveDraft(); err != nil {
			t.Fatal(err)
		}

		got, err := c.agent.Session().LoadDraft()
		if err != nil || got.Text != want || len(got.Images) != images || got.Images[images-1] != "prior-img" {
			t.Fatal(got, err)
		}
	}
}

func TestQueueEditDoesNotPersistParkedCommands(t *testing.T) {
	c := localChat(t)
	for _, command := range []string{"!local-only", "/model main", "  /model main"} {
		c.queueDraft = &agent.Input{Text: command}
		c.setDraft(agent.Input{Text: "edit", Images: []string{"image"}})

		if err := c.saveDraft(); err != nil {
			t.Fatal(err)
		}

		got, err := c.agent.Session().LoadDraft()
		if err != nil || got.Text != "edit" || len(got.Images) != 1 {
			t.Fatal(got, err)
		}
	}
}

func TestRecoveredDraftImageLimit(t *testing.T) {
	c := localChat(t)
	first := agent.Input{Text: "one", Images: []string{"1", "2", "3"}}
	second := agent.Input{Text: "two", Images: []string{"4", "5"}}
	c.queue = []queuedInput{{Input: first}, {Input: second}}
	c.recoverPending()

	if !c.validImages() || c.currentInput().Text != "one" {
		t.Fatal(c.currentInput())
	}

	if err := c.saveDraft(); err != nil {
		t.Fatal(err)
	}

	c.composer = composer{editor: c.editor}
	c.recoverDraft()

	if got := c.currentInput(); got.Text != "one" || strings.Join(got.Images, "") != "123" {
		t.Fatal(got)
	}

	c.afterDraftSent()

	if got := c.currentInput(); got.Text != "two" || strings.Join(got.Images, "") != "45" || len(c.queue) != 0 {
		t.Fatal(got)
	}
}

func TestInitialCommandParksSavedDraft(t *testing.T) {
	c := localChat(t)

	s := c.agent.Session()
	if err := s.SaveDraft(agent.Input{Text: "saved earlier", Images: []string{"screenshot"}}); err != nil {
		t.Fatal(err)
	}

	c.initial = "/status"
	c.Init()

	if c.editor.Value() != "/status" || len(c.images) != 0 {
		t.Fatal("draft attached to command")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEsc})
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlD})

	if err := c.saveDraft(); err != nil {
		t.Fatal(err)
	}

	in, err := s.LoadDraft()
	if err != nil || in.Text != "saved earlier" || len(in.Images) != 1 {
		t.Fatal(in, err)
	}
}

func TestCanceledTakenSteeringRestoresImages(t *testing.T) {
	c := localChat(t)
	_ = c.send("start")
	c.setDraft(agent.Input{Text: "update", Images: []string{"i"}})
	c.pushSteering("update")
	c.steer.Take()
	c.showDelivered()
	c.setInput("later")
	c.Update(result{err: context.Canceled})

	if got := c.currentInput(); got.Text != "update\nlater" || len(got.Images) != 1 {
		t.Fatal(got)
	}
}

func TestStageSubmissionKeepsParkedDraftAndReviewOrder(t *testing.T) {
	c := localChat(t)

	s := c.agent.Session()
	if err := s.SaveDraft(agent.Input{Text: "previous"}); err != nil {
		t.Fatal(err)
	}

	c.queueDraft = &agent.Input{Text: "parked", Images: []string{"screen"}}

	c.recovered = []agent.Input{{Text: "last"}}
	if err := c.stageSubmission(agent.Input{Text: "edit"}); err != nil {
		t.Fatal(err)
	}

	drafts, err := s.LoadDrafts()
	if err != nil || len(drafts) != 3 || drafts[0].Text != "edit" || drafts[1].Text != "parked" || len(drafts[1].Images) != 1 || drafts[2].Text != "last" {
		t.Fatal(drafts, err)
	}
}

func TestReviewReleasesPreviousDraftAttachments(t *testing.T) {
	c := testChat(t)
	drafts := []agent.Input{{Text: "first", Images: []string{"screen"}}, {Text: "second", Images: []string{"other"}}}
	c.reviewDrafts(drafts)

	if drafts[0].Images != nil || len(c.images) != 1 || c.images[0] != "screen" {
		t.Fatal("first attachment retained or lost")
	}

	c.afterDraftSent()

	if drafts[1].Images != nil || c.recovered != nil || len(c.images) != 1 || c.images[0] != "other" {
		t.Fatal("last attachment retained or lost")
	}
}

func TestLocalShellRecall(t *testing.T) {
	c := localChat(t)
	c.setInput("!printf shared")

	enter := tea.KeyMsg{Type: tea.KeyEnter}
	c.Update(c.key(enter)())
	c.finishShell(shellResult{command: "hidden", output: "-----BEGIN PRIVATE KEY-----"})
	c.key(tea.KeyMsg{Type: tea.KeyUp})

	if got := c.editor.Value(); got != "!printf shared" {
		t.Fatalf("recalled %q", got)
	}

	if c.key(enter) != nil || c.cancel != nil {
		t.Fatal("recalled command executed without confirmation")
	}
}

func TestLocalShellPathCompletion(t *testing.T) {
	c := localChat(t)

	dir := filepath.Join(c.agent.Session().WorkingDirectory(), "fixtures")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"test-one", "test-two", "file ;$x"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for input, want := range map[string]string{
		"!ls fix":              "!ls fixtures/",
		"!!cat fixtures/te":    "!!cat fixtures/test-",
		"!cat fixtures/test-o": "!cat fixtures/test-one",
		"!cat fixtures/fi":     `!cat fixtures/file\ \;\$x`,
		"!cat fixtures/no":     "!cat fixtures/no",
	} {
		c.setInput(input)
		c.key(tea.KeyMsg{Type: tea.KeyTab})

		if got := c.editor.Value(); got != want {
			t.Errorf("Tab on %q: got %q, want %q", input, got, want)
		}
	}
}

func TestPromptDuringSharedBash(t *testing.T) {
	c := localChat(t)

	c.resetTasks(c.agent)
	defer c.agent.DisableTasks()

	cmd := c.localBash("!touch ready; sleep 30")
	defer c.finish()

	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()

	deadline := time.Now().Add(3 * time.Second)

	for {
		if _, err := os.Stat(filepath.Join(c.agent.Session().WorkingDirectory(), "ready")); err == nil {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("command did not start")
		}

		time.Sleep(time.Millisecond)
	}

	c.setInput("continue")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	c.cfg.UI.BackgroundOnSteer = true
	c.key(tea.KeyMsg{Type: tea.KeyCtrlQ})

	if len(c.tasks.List()) != 0 || c.editor.Value() != "continue" {
		t.Fatal("disabled or queued prompt detached Bash")
	}

	c.key(tea.KeyMsg{Type: tea.KeyLeft})

	if !strings.Contains(c.editorHint(), "background Bash") {
		t.Fatal("missing background hint")
	}

	if c.key(tea.KeyMsg{Type: tea.KeyEnter}) == nil || c.operation != answering || len(c.tasks.List()) != 1 || c.submitted.Text != "continue" {
		t.Fatal("prompt did not background shared Bash")
	}

	c.Update(<-done)

	if c.operation != answering || len(c.history) != 2 || !strings.Contains(c.View(), "Background task 1") {
		t.Fatal("late shell result interrupted the turn", c.View())
	}
}
