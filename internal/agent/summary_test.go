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

package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestSummarizeTextAndResume(t *testing.T) {
	home := t.TempDir()
	a := persistedAgent(t, home)
	s := a.session

	old := strings.Repeat("older decision ", 1000)
	for _, q := range []string{old, "latest question"} {
		if _, err := a.Turn(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}

	before := s.Total.Requests
	last := s.LastTurn

	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		if r.mode != textOnly || len(r.tools) > 0 || len(r.history) != 6 || r.history[3].Content != old || !strings.Contains(r.history[5].Content, "keep decisions") {
			t.Fatal("wrong summary input", len(r.history))
		}

		return completion{message: message{Role: "assistant", Content: "checkpoint one"}, measured: true, promptTokens: 2500, completionTokens: 3}, nil
	})
	if _, err := a.Summarize(t.Context(), "keep decisions"); err != nil {
		t.Fatal(err)
	}

	if s.Total.Requests != before+1 || s.LastTurn != last || s.Messages[3].Content != old || s.summaryEnd() != 5 {
		t.Fatal("summary changed transcript or turn counters")
	}

	fork, child, err := a.Branch(true, "")
	if err != nil {
		t.Fatal(err)
	}
	defer fork.Close()

	if len(child.context("")) != 4 {
		t.Fatal("fork lost summary")
	}

	edit, _, err := a.EditBranch(3)
	if err != nil {
		t.Fatal(err)
	}
	defer edit.Close()

	if edit.Summary != nil {
		t.Fatal("summary leaked past edit")
	}

	s.Close()

	next, err := s.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()

	resumed, err := next.Start(a.config(), "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	h := resumed.context("")
	if len(h) != 4 || !strings.Contains(h[1].Content, "checkpoint one") || h[2].Content != "latest question" || h[3].Content != "answer" {
		t.Fatal("bad projection")
	}

	resumed.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		if !strings.Contains(r.history[1].Content, "checkpoint one") {
			t.Fatal("missing prior summary")
		}

		return completion{message: message{Role: "assistant", Content: "checkpoint two"}}, nil
	})
	for _, q := range []string{old, "newest"} {
		if _, err = resumed.Turn(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}

	if _, err = resumed.Summarize(t.Context(), ""); err != nil || next.summaryEnd() != 9 || len(resumed.context("")) != 4 {
		t.Fatal(err, next.summaryEnd())
	}

	if err = resumed.RestoreContext(); err != nil || len(resumed.context("")) != 11 || !next.ContextPaused {
		t.Fatal("restore", err)
	}
}

func TestSummaryToolBoundaries(t *testing.T) {
	a := checkpointChat(t)
	s := a.session
	// One long user turn with multiple tool calls.
	s.Messages = s.Messages[:len(s.Messages)-4]

	cut := summaryCut(s.Messages, 1)
	if cut == 0 || s.Messages[cut].Role == "tool" {
		t.Fatal(cut)
	}

	p := ContextPolicy{Window: 5800}

	cut = p.fitSummary(s.Messages[:cut], message{})
	if cut == 0 || s.Messages[cut].Role == "tool" {
		t.Fatal(cut)
	}
}

func TestCanceledSummaryKeepsContext(t *testing.T) {
	a := checkpointChat(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		cancel()
		return completion{message: message{Content: "partial"}, promptTokens: 50, measured: true}, nil
	})

	before := a.session.Total.Requests
	if _, err := a.Summarize(ctx, ""); !errors.Is(err, context.Canceled) || a.session.Summary != nil || a.session.Total.Requests != before+1 {
		t.Fatal(err)
	}
}

func TestFillAction(t *testing.T) {
	if (ContextPolicy{Action: "invalid"}).Validate() == nil {
		t.Fatal("accepted unknown action")
	}

	for _, tc := range []struct {
		name, action string
		budget       Budget
		want         int
	}{
		{"default", "", 7000, 1}, {"local", "archive", 7000, 0}, {"compact", "compact", 7000, 1}, {"fallback", "hybrid", 7000, 1}, {"off", "compact", DisabledBudget, 0}, {"warm", "compact", 9000, 0}, {"paused", "compact", 7000, 0}, {"overflow", "compact", AutoBudget, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()

			a := persistedAgent(t, home)
			if _, err := a.Turn(t.Context(), strings.Repeat("long transcript ", 1000)); err != nil {
				t.Fatal(err)
			}

			a.SetContextPolicy(ContextPolicy{Action: tc.action, Budget: tc.budget})
			s := a.session
			s.ContextPaused = tc.name == "paused"
			summaries, normal := 0, 0
			a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
				if r.mode == textOnly {
					summaries++

					if len(r.tools) != 0 || s.stored != len(s.Messages)-1 {
						t.Fatal("pending input persisted or tools available")
					}

					for _, m := range r.history {
						if m.Content == "fresh input" {
							t.Fatal("summary contains pending prompt")
						}
					}

					return completion{message: message{Role: "assistant", Content: "summary data"}, measured: true, promptTokens: 5000}, nil
				}

				normal++
				if tc.name == "overflow" && normal == 1 {
					return completion{}, errContextFull
				}

				if r.history[len(r.history)-1].Content != "fresh input" || strings.Contains(r.history[1].Content, "summary data") != (tc.want == 1) {
					t.Fatal("bad main request")
				}

				return completion{message: message{Role: "assistant", Content: "answer"}, measured: true, promptTokens: 70}, nil
			})

			before := s.Total.Requests
			if _, err := a.Turn(t.Context(), "fresh input"); err != nil || summaries != tc.want || s.Total.Requests-before != tc.want+1 {
				t.Fatal(err, summaries, s.Total.Requests-before)
			}
		})
	}
}

func TestHybridArchiveEnough(t *testing.T) {
	a := checkpointChat(t)
	a.SetContextPolicy(ContextPolicy{Action: "hybrid", Budget: 8000})

	a.session.ContextTokens = 8300
	if _, err := a.Turn(t.Context(), "next"); err != nil || a.session.Summary != nil || a.ArchivedCount() == 0 {
		t.Fatal(err, a.ArchivedCount())
	}
}

func TestAutoSummaryCancellationDoesNotCommitPrompt(t *testing.T) {
	a := checkpointChat(t)
	s := a.session
	a.SetContextPolicy(ContextPolicy{Action: "compact", Budget: 1})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		cancel()
		return completion{measured: true, promptTokens: 100}, context.Canceled
	})
	n, before := len(s.Messages), s.Total.Requests

	if _, err := a.Turn(ctx, "not sent"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	s.Close()

	next, err := s.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()

	if next.Total.Requests != before+1 || len(next.Messages) != n || next.Summary != nil {
		t.Fatal("usage lost or pending prompt committed")
	}
}
