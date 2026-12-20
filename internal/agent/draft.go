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
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

type savedDraft struct {
	Submitting int `json:",omitempty"`
	Binding    string
	Input      Input
	Remaining  []Input `json:",omitempty"`
}

const draftLimit = 64 << 20

// Drafts are private, local editor state, never journal entries or selections.
func (s *Session) SaveDraft(input Input, remaining ...Input) error {
	return s.saveDraft(savedDraft{Input: input, Remaining: remaining})
}

// StageSubmission protects a previously saved draft until the journal contains
// its input. Do not start a new draft log for ordinary outgoing prompts.
func (s *Session) StageSubmission(input Input, remaining []Input) error {
	if s.dir == "" {
		return nil
	}

	if _, err := os.Lstat(filepath.Join(s.dir, "draft.json")); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}

	return s.saveDraft(savedDraft{Input: input, Remaining: remaining, Submitting: len(s.Messages)})
}

func (s *Session) saveDraft(d savedDraft) error {
	if s.dir == "" {
		return nil
	}

	if s.lock == nil {
		return errors.New("session not locked")
	}

	path := filepath.Join(s.dir, "draft.json")
	if d.Input.Text == "" && len(d.Input.Images) == 0 && len(d.Remaining) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		// Unpublish a draft without removing the directory locked by this editor.
		if s.DraftOnly && !s.HasTurns() && len(s.Failures) == 0 {
			if err := os.Remove(filepath.Join(s.dir, "session.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}

			s.stored, s.Offset = 0, 0
			s.DraftOnly = false
			s.Title = ""
		}

		return nil
	}

	if s.Alias == "" {
		return errors.New("choose a model to save a draft")
	}

	d.Binding = s.Binding

	data, err := json.Marshal(d)
	if err != nil {
		return err
	}

	if len(data) > draftLimit {
		return errors.New("draft exceeds 64 MiB")
	}

	if err := writePrivate(s.dir, "draft.json", data); err != nil {
		return err
	}

	if len(s.Messages) == 1 && !s.Saved() {
		next := s.sessionMeta
		next.Title = "Draft"

		next.DraftOnly = true

		return s.updateMeta(next)
	}

	return nil
}

func (s *Session) LoadDraft() (Input, error) {
	input, _, err := s.LoadDrafts()
	return input, err
}

// Commit approval for this exact local snapshot with the new connection.
// A failed metadata replacement leaves the old binding and draft intact.
func draftApproval(binding string, data []byte) string {
	if len(data) == 0 {
		return ""
	}

	return fmt.Sprintf("%s:%x", binding, sha256.Sum256(data))
}

func (s *Session) readDraft() (savedDraft, []byte, error) {
	if s.dir == "" {
		return savedDraft{}, nil, nil
	}

	path := filepath.Join(s.dir, "draft.json")

	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return savedDraft{}, nil, nil
	}

	if err != nil {
		return savedDraft{}, nil, err
	}

	if !info.Mode().IsRegular() || info.Size() > draftLimit {
		return savedDraft{}, nil, errors.New("invalid draft file")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return savedDraft{}, nil, err
	}

	var saved savedDraft
	if err := json.Unmarshal(data, &saved); err != nil {
		return savedDraft{}, nil, err
	}

	if saved.Binding != s.Binding && (s.DraftApproval == "" || s.DraftApproval != draftApproval(s.Binding, data)) {
		return savedDraft{}, nil, errors.New("draft belongs to another connection")
	}

	return saved, data, nil
}

func (s *Session) LoadDrafts() (Input, []Input, error) {
	saved, _, err := s.readDraft()
	if err != nil {
		return Input{}, nil, err
	}
	// Pending skills may precede the submitted input. A later identical
	// prompt elsewhere in the journal must not consume this draft.
	i := saved.Submitting
	if i > 0 && i < s.stored {
		for i < s.stored && s.Messages[i].Role == "system" {
			i++
		}

		if i < s.stored {
			m := s.Messages[i]
			if m.Role == "user" && !m.LocalBash && m.Content == saved.Input.Text && slices.Equal(m.Images, saved.Input.Images) {
				if len(saved.Remaining) == 0 {
					return Input{}, nil, nil
				}

				return saved.Remaining[0], saved.Remaining[1:], nil
			}
		}
	}

	return saved.Input, saved.Remaining, nil
}

func (s *Session) emptyDraft() bool {
	if !s.DraftOnly || len(s.Failures) > 0 {
		return false
	}

	_, err := os.Lstat(filepath.Join(s.dir, "draft.json"))

	return errors.Is(err, os.ErrNotExist)
}
