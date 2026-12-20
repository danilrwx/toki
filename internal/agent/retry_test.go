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
	"slices"
	"strings"
	"testing"
)

func TestRetryRolledBackInput(t *testing.T) {
	a := New(Model{ID: "one"}, nil, "")
	input := Input{Text: "question", Images: []string{"screenshot"}}
	extra := Input{Text: "correction", Images: []string{"second"}}
	attempts := 0

	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		attempts++

		if len(r.history) != 3 || r.history[1].Content != input.Text || !slices.Equal(r.history[1].Images, input.Images) || r.history[2].Content != extra.Text || !slices.Equal(r.history[2].Images, extra.Images) {
			t.Fatal("wrong prompt or attachments")
		}

		if attempts == 1 {
			return completion{}, errors.New("offline")
		}

		return completion{message: message{Role: "assistant", Content: "ok"}}, nil
	})
	if _, err := a.StreamTurn(t.Context(), input, func() []Input { return []Input{extra} }, nil); err == nil || !a.CanRetry() || a.session.HasTurns() {
		t.Fatal(err)
	}

	if text, err := a.Retry(t.Context(), nil, nil); err != nil || text != "ok" || attempts != 2 || a.CanRetry() {
		t.Fatal(text, err)
	}

	if _, err := a.Retry(t.Context(), nil, nil); err == nil || attempts != 2 {
		t.Fatal("retried success")
	}
}

func TestRetryAfterToolAndResume(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	runs := 0
	shell := shellFunc(func(context.Context, string, []string) (shellOutput, error) {
		runs++
		return shellOutput{Text: "already done"}, nil
	})
	a.shell = shell

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		if runs > 0 {
			return completion{}, errors.New("connection lost")
		}

		return completion{message: message{Role: "assistant", Calls: []call{invocationFor("once", "bash", `{"command":"run"}`)}}}, nil
	})
	if _, err := a.Turn(t.Context(), "task"); err == nil || runs != 1 || !a.CanRetry() {
		t.Fatal(err, runs)
	}

	s := a.Session()
	s.Close()

	resumed, err := OpenSessionAt(s.paths.home, s.paths.cwd, true)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()

	b, err := resumed.Start(a.config(), "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	b.shell = shell
	attempts := 0

	b.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		if r.mode != textOnly || !slices.ContainsFunc(r.history, func(m message) bool {
			return m.Role == "tool" && m.CallID == "once" && strings.Contains(m.Content, "already done")
		}) {
			t.Fatal("retry lost results or enabled tools")
		}

		attempts++
		if attempts == 1 {
			return completion{}, errors.New("offline again")
		}

		return completion{message: message{Role: "assistant", Content: "finished"}}, nil
	})
	if _, err = b.Retry(t.Context(), nil, nil); err == nil || !b.CanRetry() {
		t.Fatal(err)
	}

	if text, err := b.Retry(t.Context(), nil, nil); err != nil || text != "finished" || runs != 1 || b.CanRetry() {
		t.Fatal(text, err, runs)
	}
}

func TestRetryDoesNotTransferFailedInput(t *testing.T) {
	a := New(Model{ID: "one", URL: "https://one.test"}, nil, "")

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) { return completion{}, errors.New("offline") })
	if _, err := a.Turn(t.Context(), "private"); err == nil || !a.CanRetry() {
		t.Fatal(err)
	}

	if err := a.ApproveConnection("two", Model{ID: "two", URL: "https://two.test"}); err != nil || a.CanRetry() {
		t.Fatal(err)
	}
}

func TestCanceledSteeringReturnedOnce(t *testing.T) {
	a := persistedAgent(t, t.TempDir())

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	_, err := a.StreamTurn(ctx, Input{Text: "question"}, func() []Input { cancel(); return []Input{{Text: "change", Images: []string{"screenshot"}}} }, nil)
	if !errors.Is(err, context.Canceled) || !a.CanRetry() {
		t.Fatal(err)
	}

	got := a.TakeCanceledInputs()
	if len(got) != 2 || got[0].Text != "question" || got[1].Text != "change" || len(got[1].Images) != 1 || a.CanRetry() || a.TakeCanceledInputs() != nil {
		t.Fatal(got)
	}
}
