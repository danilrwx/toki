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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBranchHistoryAndUsage(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)

	s, err := OpenSessionAt(home, ".", false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	m := Model{ID: "a", URL: "https://example.test"}

	a, err := s.Start(m, "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	if err := a.SetEffort("high"); err != nil {
		t.Fatal(err)
	}

	cached := 80
	rate := 0.5
	a.model.Prices = &Prices{Input: 1, Output: 2, Cached: &rate}
	a.record(completion{promptTokens: 100, completionTokens: 20, measured: true, cached: &cached})

	s.Messages = append(s.Messages, message{Role: "user", Content: "before"}, message{Role: "assistant", Content: "answer"})
	if err := s.saveTurn(); err != nil {
		t.Fatal(err)
	}

	if !s.Total.CostKnown || s.Total.Cost != 0.0001 || s.Total.Cached != 80 {
		t.Fatal(s.Total)
	}

	original := filepath.Join(a.outputDir, "123.log")
	if err := os.WriteFile(original, []byte("raw"), 0o600); err != nil {
		t.Fatal(err)
	}

	next, b, err := a.Branch(true, "")
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()

	if next.promptKey() != s.promptKey() || next.cacheKey == s.cacheKey {
		t.Fatal("fork must share only prompt affinity")
	}

	if next.Total.Requests != 0 || next.PromptTokens != 100 || b.model.Reasoning != "high" {
		t.Fatal("bad branch")
	}

	b.session.Messages[1].Content = "changed"
	if s.Messages[1].Content != "before" {
		t.Fatal("shared history")
	}

	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}

	if data, err := os.ReadFile(filepath.Join(b.outputDir, "123.log")); err != nil || string(data) != "raw" {
		t.Fatal(err)
	}

	next.Close()

	restored, err := OpenSessionAt(home, ".", true)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()

	if restored.promptKey() != s.promptKey() {
		t.Fatal("lost saved affinity")
	}

	if restored.Parent != filepath.Base(s.dir) || restored.dir != next.dir || restored.Effort == nil || *restored.Effort != "high" {
		t.Fatal("latest not fork")
	}

	list, err := restored.List()
	if err != nil || len(list) != 2 || list[0].Title != "before" || slices.Collect(list[0].RecentPrompts)[0] != "before" {
		t.Fatal(list, err)
	}
}

func TestEditAndReference(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)

	s, err := OpenSessionAt(home, ".", false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	m := Model{ID: "a", URL: "https://example.test"}

	a, err := s.Start(m, "main", nil, "private skill")
	if err != nil {
		t.Fatal(err)
	}

	s.Messages = append(s.Messages, message{Role: "user", Content: "before"}, message{Role: "assistant", Content: "answer"}, message{Role: "user", Content: "old"}, message{Role: "assistant", Content: "last"})
	if err := s.saveTurn(); err != nil {
		t.Fatal(err)
	}

	branch, b, err := a.EditBranch(3)
	if err != nil {
		t.Fatal(err)
	}
	defer branch.Close()

	if branch.Parent != s.ID() || branch.Saved() || len(b.session.Messages) != 3 || len(s.Messages) != 5 || b.session.Messages[2].Content != "answer" {
		t.Fatal("bad branch")
	}

	if _, _, err := a.EditBranch(2); err == nil {
		t.Fatal("accepted assistant")
	}

	other, target, err := a.Branch(false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()

	ref, err := other.Reference(s.ID())
	if err != nil || !strings.Contains(ref, "$TOKI_OUTPUT/") || strings.Contains(ref, "answer") {
		t.Fatal(ref, err)
	}

	data, err := os.ReadFile(filepath.Join(target.outputDir, s.ID()+".log"))
	if err != nil || !strings.Contains(string(data), "answer") || strings.Contains(string(data), "private skill") {
		t.Fatal(err, string(data))
	}

	other.Endpoint = "another"
	if _, err := other.Reference(s.ID()); err == nil {
		t.Fatal("other endpoint")
	}

	if _, err := other.Reference("chat-../secret"); err == nil {
		t.Fatal("invalid id")
	}
}

func TestSwitchModelBeforeResume(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)

	s, err := OpenSessionAt(home, ".", false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	m := Model{ID: "a", URL: "https://example.test"}

	a, err := s.Start(m, "first", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	s.Messages = append(s.Messages, message{Role: "user", Content: "prompt"}, message{Role: "assistant", Content: "done"})

	if err := a.SetEffort("high"); err != nil {
		t.Fatal(err)
	}

	if err = s.saveTurn(); err != nil {
		t.Fatal(err)
	}

	if err = a.SwitchModel("first", m); err != nil || s.Effort == nil {
		t.Fatal("reselect reset effort", err)
	}

	m.ID = "b"
	if err = a.SwitchModel("second", m); err != nil {
		t.Fatal(err)
	}

	s.Close()

	reopened, err := OpenSessionAt(home, ".", true)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()

	if reopened.Alias != "second" || reopened.ModelID != "b" || len(reopened.Messages) != 3 {
		t.Fatal("model selection not persisted")
	}
}

func TestDirectorySessions(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	first := filepath.Join(root, "one", "project")
	second := filepath.Join(root, "two", "project")
	child := filepath.Join(first, "sub")

	link := filepath.Join(root, "link")
	if err := os.Symlink(first, link); err != nil {
		t.Fatal(err)
	}

	model := Model{ID: "test", URL: "https://example.test"}
	save := func(dir, text string) string {
		t.Helper()

		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}

		t.Chdir(dir)

		s, err := OpenSessionAt(home, ".", false)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()

		if _, err = s.Start(model, "test", nil, ""); err != nil {
			t.Fatal(err)
		}

		s.Messages = append(s.Messages, message{Role: "user", Content: text}, message{Role: "assistant", Content: "answer"})
		if err = s.saveTurn(); err != nil {
			t.Fatal(err)
		}

		return s.ID()
	}
	id := save(first, "first")
	later := save(first, "later")
	other := save(second, "other")
	nested := save(child, "nested")

	t.Chdir(link)

	base, err := OpenSessionAt(home, ".", false)
	if err != nil {
		t.Fatal(err)
	}

	if list, err := base.List(); err != nil || len(list) != 2 {
		t.Fatal("wrong project list", err, len(list))
	}

	if _, err = base.OpenSaved(other); err == nil {
		t.Fatal("cross-project session")
	}

	chosen, err := base.OpenSaved(id)
	if err != nil {
		t.Fatal(err)
	}

	if _, err = chosen.Start(model, "test", nil, ""); err != nil {
		t.Fatal(err)
	}

	if _, err = chosen.Reference(nested); err == nil {
		t.Fatal("cross-project reference")
	}

	chosen.Close()

	for dir, want := range map[string]string{first: later, link: later, second: other, child: nested} {
		t.Chdir(dir)

		s, err := OpenSessionAt(home, ".", true)
		if err != nil {
			t.Fatal(err)
		}

		if s.ID() != want {
			t.Fatalf("%s: %s != %s", dir, s.ID(), want)
		}

		s.Close()
	}
}

func TestResumeEffortUsesCurrentDefault(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		base *string
		want string
	}{
		{"legacy", nil, "low"},
		{"changed", new("medium"), "low"},
		{"unchanged", new("low"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			a := persistedAgent(t, home)
			s := a.Session()
			s.Effort, s.EffortBase = new(""), tc.base

			if err := s.save(); err != nil {
				t.Fatal(err)
			}

			s.Close()

			resumed, err := OpenSessionAt(home, home, true)
			if err != nil {
				t.Fatal(err)
			}
			defer resumed.Close()

			m := a.config()
			m.Reasoning = "low"

			b, err := resumed.Start(m, "test", nil, "")
			if err != nil {
				t.Fatal(err)
			}

			if got := b.Effort(); got != tc.want {
				t.Fatalf("resumed effort = %q, want %q", got, tc.want)
			}

			next, child, err := b.Branch(false, "")
			if err != nil {
				t.Fatal(err)
			}
			defer next.Close()

			if child.Effort() != "low" || next.Effort != nil {
				t.Fatal("new chat inherited session effort instead of the configured default")
			}
		})
	}
}

func TestFailedReferenceKeepsPreviousOutput(t *testing.T) {
	home := t.TempDir()
	a := persistedAgent(t, home)
	s := a.session

	target, _, err := a.Branch(false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()

	if err := a.IncludeLocal("pwd", "local observation"); err != nil {
		t.Fatal(err)
	}

	if _, err := target.Reference(s.ID()); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(target.dir, "output", s.ID()+".log")

	before, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(before), "local observation") {
		t.Fatal("unexpected export")
	}

	if err := os.Truncate(filepath.Join(s.dir, "messages.jsonl"), s.Offset-5); err != nil {
		t.Fatal(err)
	}

	if _, err := target.Reference(s.ID()); err == nil {
		t.Fatal("accepted truncated journal")
	}

	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("published partial export")
	}
}

func TestExplicitCrossEndpointReference(t *testing.T) {
	home := t.TempDir()
	source := persistedAgent(t, home)

	target := persistedAgent(t, home).session
	if err := source.IncludeLocal("pwd", "private-local"); err != nil {
		t.Fatal(err)
	}

	target.Binding = "different"

	list, err := target.List()
	if err != nil {
		t.Fatal(err)
	}

	var selected Summary

	for _, s := range list {
		if s.ID == source.session.ID() {
			selected = s
		}
	}

	if !selected.DifferentEndpoint() {
		t.Fatal("missing warning for binding change")
	}

	target.Endpoint = "new-target"
	if _, err := target.ReferenceSelected(selected); err == nil {
		t.Fatal("accepted stale selection")
	}

	target.Endpoint = source.session.Endpoint
	if _, err := target.ReferenceSelected(selected); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(target.dir, "output", selected.ID+".log"))
	if err != nil || !strings.Contains(string(data), "answer") || strings.Contains(string(data), "private-local") {
		t.Fatal("invalid text snapshot", err)
	}

	if _, err := target.Reference(selected.ID); err == nil {
		t.Fatal("selection changed default policy")
	}
}
