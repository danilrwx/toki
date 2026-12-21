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
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDraftIsolation(t *testing.T) {
	home := t.TempDir()
	a := persistedAgent(t, home)
	s := a.session

	other, _, err := a.Branch(false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()

	if err := other.SaveDraft(Input{Text: "new", Images: []string{"screenshot"}}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(filepath.Join(other.dir, "draft.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(err)
	}

	if id, err := latestID(s.root); err != nil || id != s.ID() {
		t.Fatal("draft selected another chat")
	}

	if draft, err := s.LoadDraft(); err != nil || draft.Text != "" {
		t.Fatal("cross-session draft")
	}

	other.Close()

	if other.SaveDraft(Input{}) == nil {
		t.Fatal("unlocked save")
	}

	next, err := s.OpenSaved(other.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()

	draft, err := next.LoadDraft()
	if err != nil || draft.Text != "new" || len(draft.Images) != 1 || draft.Images[0] != "screenshot" || next.HasTurns() {
		t.Fatal("draft not restored")
	}

	data, err := os.ReadFile(filepath.Join(other.dir, "messages.jsonl"))
	if err != nil || strings.Contains(string(data), "screenshot") {
		t.Fatal("attachment leaked to journal")
	}

	next.Binding = "changed"
	if _, err = next.LoadDraft(); err == nil {
		t.Fatal("transferred draft to new endpoint")
	}

	if err := next.SaveDraft(Input{}); err != nil {
		t.Fatal(err)
	}

	if draft, err = next.LoadDraft(); err != nil || draft.Text != "" {
		t.Fatal("failed to clear")
	}
}

func TestLocalBashResume(t *testing.T) {
	home := t.TempDir()

	s, err := OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	a, err := s.Start(Model{ID: "test"}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	const command = "echo one >> runs; cat runs"

	out, err := a.RunLocal(t.Context(), command, false)
	if err != nil || out != "exit 0\none\n" || s.Saved() {
		t.Fatal(err)
	}

	if err := a.IncludeLocal(command, out); err != nil {
		t.Fatal(err)
	}

	s.Close()

	next, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()

	data, err := os.ReadFile(filepath.Join(home, "runs"))
	if err != nil || string(data) != "one\n" || len(next.Messages) != 2 || !strings.Contains(next.projection()[1].Content, out) {
		t.Fatal("missing result or replayed command")
	}

	if _, ok := next.Input(1); ok {
		t.Fatal("shell output is editable prompt")
	}
}

func TestDraftOnlyIsNeverLegacyActivity(t *testing.T) {
	home := t.TempDir()

	s, err := OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	a, err := s.Start(Model{ID: "test"}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	for _, text := range []string{"first", "", "again", ""} {
		if err := s.SaveDraft(Input{Text: text}); err != nil {
			t.Fatal(err)
		}

		list, err := s.List()
		if err != nil || (len(list) == 1) != (text != "") {
			t.Fatal(text, len(list), err)
		}

		if _, err := latestID(s.root); !errors.Is(err, ErrNoSession) {
			t.Fatal("draft selected", err)
		}
	}

	if err := a.IncludeLocal("fixture", "done"); err != nil {
		t.Fatal(err)
	}

	s.Close()

	opened, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()

	if !opened.HasTurns() || opened.DraftOnly {
		t.Fatal("lost first turn after draft clear")
	}
}

func TestDraftMetadataAfterFailedCommit(t *testing.T) {
	a := persistedAgent(t, t.TempDir())

	s, _, err := a.Branch(false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if err = s.SaveDraft(Input{Text: "draft"}); err != nil {
		t.Fatal(err)
	}

	s.Messages = append(s.Messages, message{Role: "user", Content: "pending"})
	if err = os.Rename(filepath.Join(s.dir, "session.json"), filepath.Join(s.dir, "prior")); err != nil {
		t.Fatal(err)
	}

	if err = os.Mkdir(filepath.Join(s.dir, "session.json"), 0o700); err != nil {
		t.Fatal(err)
	}

	if s.save() == nil || !s.DraftOnly || s.Title != "Draft" {
		t.Fatal(s.Title, s.DraftOnly)
	}
}

func TestPruneKeepsRecentlyEditedDraft(t *testing.T) {
	a := persistedAgent(t, t.TempDir())

	s, _, err := a.Branch(false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if err = s.SaveDraft(Input{Text: "old"}); err != nil {
		t.Fatal(err)
	}

	old := time.Now().Add(-40 * 24 * time.Hour)
	if err = os.Chtimes(filepath.Join(s.dir, "session.json"), old, old); err != nil {
		t.Fatal(err)
	}

	if err = s.SaveDraft(Input{Text: "new"}); err != nil {
		t.Fatal(err)
	}

	s.Close()

	if removed, err := a.session.PruneSaved(s.ID(), time.Now().Add(-30*24*time.Hour)); err != nil || removed {
		t.Fatal(removed, err)
	}
}

func TestDraftSubmissionSurvivesOnlyUntilCommit(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	s := a.session
	input := Input{Text: "question", Images: []string{"screen"}}

	rest := []Input{{Text: "next"}}
	if err := s.SaveDraft(input, rest[0]); err != nil {
		t.Fatal(err)
	}

	if err := s.StageSubmission(input, rest); err != nil {
		t.Fatal(err)
	}

	if d, err := s.LoadDraft(); err != nil || d.Text != "question" {
		t.Fatal(d, err)
	}

	committed := s.TrackInputs()
	if _, err := a.StreamTurn(t.Context(), input, nil, nil); err != nil || committed() != 1 {
		t.Fatal(err, committed())
	}

	s.Close()

	opened, err := s.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()

	if d, err := opened.LoadDraft(); err != nil || d.Text != "next" || len(d.Images) != 0 {
		t.Fatal(d, err)
	}
}

func TestDraftApprovalIsAtomicAndSnapshotBound(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	s := a.session
	other := a.config()
	other.URL = "https://second.invalid"

	if err := s.SaveDraft(Input{Text: "question", Images: []string{"screen"}}); err != nil {
		t.Fatal(err)
	}

	s.store = failingStore{}

	if a.ApproveConnection("second", other) == nil {
		t.Fatal("accepted failed commit")
	}

	s.store = nil
	if _, err := s.LoadDraft(); err != nil {
		t.Fatal(err)
	}

	if err := a.ApproveConnection("second", other); err != nil {
		t.Fatal(err)
	}

	s.Close()

	opened, err := s.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()

	if input, err := opened.LoadDraft(); err != nil || len(input.Images) != 1 {
		t.Fatal(input, err)
	}

	if err := writePrivate(opened.dir, "draft.json", []byte(`{"Binding":"unrelated","Input":{"Text":"other"}}`)); err != nil {
		t.Fatal(err)
	}

	if _, err := opened.LoadDraft(); err == nil {
		t.Fatal("approval reused for unrelated draft")
	}
}
