// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPersistentTurn(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	a.Configure(Settings{Autonomy: Autonomy{Mode: "persistent"}})

	var commands []string

	a.shell = shellFunc(func(_ context.Context, cmd string, _ []string) (shellOutput, error) {
		commands = append(commands, cmd)
		return shellOutput{Text: "ok"}, nil
	})
	steps := 0
	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		steps++

		if !strings.Contains(r.history[0].Content, persistencePrompt) {
			t.Fatal("missing persistence prompt")
		}

		last := r.history[len(r.history)-1]
		m := message{Role: "assistant"}

		switch steps {
		case 1:
			m.Calls = []call{invocationFor("a", "bash", `{"command":"build"}`)}
		case 2:
			m.Content = "draft"
			r.preview(m.Content)
		case 3, 6:
			if last.Content != reviewPrompt || r.mode != textOnly || len(r.tools) > 0 || r.preview != nil {
				t.Fatal("expected private text-only review")
			}

			m.Content = `{"status":"complete"}`
			if steps == 3 {
				if r.history[len(r.history)-2].Content != "draft" {
					t.Fatal("missing draft")
				}

				m.Content = `{"status":"continue","reason":"test the build"}`
			}
		case 4:
			if !strings.Contains(last.Content, "test the build") || r.mode != withTools {
				t.Fatal("missing correction")
			}

			m.Calls = []call{invocationFor("b", "bash", `{"command":"test"}`)}
		case 5:
			m.Content = "verified"
		default:
			t.Fatal("unexpected request")
		}

		return completion{message: m, measured: true, promptTokens: steps * 10, completionTokens: 1}, nil
	})

	answer, err := a.StreamTurn(t.Context(), Input{Text: "build and test"}, nil, func(text string) {
		if text != "" {
			t.Fatal("leaked draft")
		}
	})
	if err != nil || answer != "verified" || strings.Join(commands, ",") != "build,test" {
		t.Fatal(answer, err, commands)
	}

	msgs := a.session.Messages
	if len(msgs) != 9 || len(msgs[8].RequestUsage) != 6 || strings.Contains(msgs[0].Content, persistencePrompt) {
		t.Fatal("unexpected journal", len(msgs))
	}

	if u := a.Usage(); u.Requests != 6 || u.Input != 210 || u.Output != 6 || a.session.ContextTokens != 51 {
		t.Fatal(u, a.session.ContextTokens)
	}
}

func TestReviewBoundaries(t *testing.T) {
	const more = `{"status":"continue","reason":"verify"}`
	for _, tc := range []struct {
		name            string
		limit, cap      int
		verdict, answer string
		requests        int
	}{
		{"question", 0, 3, "", "draft", 1},
		{"normal", 0, 3, "", "draft", 2},
		{"disabled", 0, 0, "", "draft", 2},
		{"reserve", 4, 3, "", "draft", 2},
		{"last", 5, 3, more, "final", 5},
		{"default", 0, -1, more, "draft", 8},
		{"blocked", 0, 3, `{"status":"blocked","reason":"need access"}`, "need access", 3},
		{"invalid", 0, 3, `{"status":"continue"}`, "", 3},
		{"cancel", 0, 3, more, "", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := persistedAgent(t, t.TempDir())

			p := Autonomy{Mode: "persistent"}
			if tc.cap >= 0 {
				p.MaxContinuations = &tc.cap
			}

			if tc.name == "normal" {
				p.Mode = "normal"
			}

			a.Configure(Settings{Autonomy: p, Limits: TurnLimits{Print: &tc.limit}})

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) { return shellOutput{}, nil })
			n := 0
			a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
				n++

				m := message{Role: "assistant", Content: "draft"}
				switch {
				case n > tc.requests:
					t.Fatal("unexpected request")
				case n == 1 && tc.name != "question" || tc.name == "last" && n == 4:
					m = message{Role: "assistant", Calls: []call{invocationFor(string(rune('a'+n)), "bash", `{"command":":"}`)}}
				case r.history[len(r.history)-1].Content == reviewPrompt:
					m.Content = tc.verdict
					if tc.name == "cancel" {
						cancel()
					}
				case r.mode == textOnly:
					m.Content = "final"
				}

				return completion{message: m}, nil
			})

			got, err := a.Turn(ctx, "task")
			if got != tc.answer || n != tc.requests || (err != nil) != (tc.answer == "") || (tc.name == "cancel" && !errors.Is(err, context.Canceled)) {
				t.Fatal(got, err, n)
			}
		})
	}
}

func TestPersistentGoalAfterCompaction(t *testing.T) {
	s := Session{Messages: []message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "old", Images: []string{"old.png"}},
		{Role: "user", Content: "goal", Images: []string{"goal.png"}},
		{Role: "assistant", Content: "progress"},
		{Role: "user", Content: "steering"},
		{Role: "assistant", Content: "more"},
	}}
	for _, end := range []int{4, 5} {
		s.Summary = &contextSummary{FirstKept: end, Text: "lossy"}
		projection := s.persistentHistory(s.projection(), 2)

		var all string
		for _, m := range projection {
			all += m.Content
		}

		if !strings.Contains(all, "goal\n[Screenshot #2]") || strings.Contains(all, "old") || strings.Count(all, "steering") != 1 || s.Summary.Text != "lossy" {
			t.Fatal(all)
		}
	}
}
