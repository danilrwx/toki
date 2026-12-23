// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"errors"
	"testing"
)

func TestSavedRecapDoesNotActivate(t *testing.T) {
	home := t.TempDir()
	first := persistedAgent(t, home)

	list, err := first.session.List()
	if err != nil || len(list) != 1 {
		t.Fatal(err, list)
	}

	latest := persistedAgent(t, home)

	r, err := list[0].Recap(t.Context())
	if err != nil || r.Prompt != "test" || r.Answer != "answer" || r.Reply == nil || r.At.IsZero() {
		t.Fatal(err, r)
	}

	if id, err := latestID(latest.session.root); err != nil || id != latest.session.ID() {
		t.Fatal("preview activated chat", id, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := list[0].Recap(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRecapUsesOnlyLastExchange(t *testing.T) {
	s := Session{Messages: []message{{Role: "user", Content: "past"}, {Role: "assistant", Content: "old answer"}, {Role: "user", Content: "new"}, {Role: "assistant", Content: "commentary", Calls: []call{invocationFor("a", "bash", `{"command":"pwd"}`)}}, {Role: "tool", Content: "private"}, {Role: "assistant", Content: "done"}}}

	r := s.LastRecap()
	if r.Prompt != "new" || r.Answer != "done" || r.Tools != 1 || r.Calls[0] != "pwd" {
		t.Fatal(r)
	}
}

func TestEditSavedListing(t *testing.T) {
	home := t.TempDir()
	first := persistedAgent(t, home).session
	id := first.ID()
	first.Close()

	last := persistedAgent(t, home).session
	if err := last.TogglePin(id); err != nil {
		t.Fatal(err)
	}

	if err := last.RenameSaved(id, "Pinned chat"); err != nil {
		t.Fatal(err)
	}

	list, err := last.List()
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}

	for _, s := range list {
		if s.ID == id {
			r, err := s.Recap(t.Context())
			if err != nil || r.Answer != "answer" || !s.Pinned || s.Title != "Pinned chat" {
				t.Fatal(s, r, err)
			}
		}
	}

	if active, err := latestID(last.root); err != nil || active != last.ID() {
		t.Fatal(active, err)
	}
}

func TestJournalRecapStartsAtLastPrompt(t *testing.T) {
	home := t.TempDir()
	a := persistedAgent(t, home)
	a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) { return shellOutput{Text: "ok"}, nil })

	step := 0
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		step++
		if step == 1 {
			return completion{message: message{Role: "assistant", Calls: []call{invocationFor("a", "bash", `{"command":"pwd"}`)}}}, nil
		}

		return completion{message: message{Role: "assistant", Content: "second answer"}}, nil
	})

	if answer, err := a.Turn(t.Context(), "second"); err != nil || answer != "second answer" {
		t.Fatal(answer, err)
	}

	list, err := a.session.List()
	if err != nil || len(list) != 1 {
		t.Fatal(err, list)
	}

	r, err := list[0].Recap(t.Context())
	if err != nil || r.Prompt != "second" || r.Answer != "second answer" || r.Tools != 1 || len(r.Calls) != 1 || r.Calls[0] != "pwd" {
		t.Fatalf("recap read the wrong exchange: %+v, %v", r, err)
	}
}
