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
	"testing"
)

func TestSideQuestionAndRename(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	s := a.Session()
	before := a.Stats()
	n := s.MessageCount()
	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		if r.mode != textOnly || len(r.tools) != 0 || len(r.history) != n+1 || r.history[n].Content != "aside" {
			t.Fatal("unexpected context")
		}

		return completion{message: message{Role: "assistant", Content: "separate"}, measured: true, promptTokens: 19, completionTokens: 3}, nil
	})

	text, u, err := a.SideQuestion(t.Context(), "aside")
	if err != nil || text != "separate" || u.Input != 19 || a.Stats().Turn != before.Turn || s.Total.Input != before.Total.Input+19 || n != s.MessageCount() || s.LastAnswer() != "answer" {
		t.Fatal(text, u, err)
	}

	old := s.Title

	s.store = failingStore{}
	if err := s.Rename("not saved"); err == nil || s.Title != old {
		t.Fatal("published failed rename")
	}

	s.store = nil
	if err := s.Rename("  New\n title "); err != nil {
		t.Fatal(err)
	}

	s.Close()

	next, err := OpenSessionAt(s.paths.home, s.paths.cwd, true)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()

	if next.Title != "New title" || next.MessageCount() != n || next.Total.Input != s.Total.Input {
		t.Fatal(next.Title)
	}
}

func TestHandoffDoesNotReplaceLastTurn(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	before := a.Stats()
	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		if r.mode != textOnly || len(r.tools) > 0 {
			t.Fatal("handoff advertised tools")
		}

		return completion{message: message{Role: "assistant", Content: "brief"}, measured: true, promptTokens: 250, completionTokens: 15}, nil
	})

	text, u, err := a.Handoff(t.Context(), "follow up")
	if err != nil || text != "brief" || u.Input != 250 {
		t.Fatal(text, u, err)
	}

	after := a.Stats()
	if after.Request != before.Request || after.Turn != before.Turn || after.Total.Input != before.Total.Input+250 || a.session.LastTurn != before.Turn {
		t.Fatal("handoff replaced main turn usage")
	}
}
