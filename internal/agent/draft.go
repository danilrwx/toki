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
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type savedDraft struct {
	Binding   string
	Input     Input
	Remaining []Input `json:",omitempty"`
}

const draftLimit = 64 << 20

// Drafts are private, local editor state, never journal entries or selections.
func (s *Session) SaveDraft(input Input, remaining ...Input) error {
	if s.dir == "" {
		return nil
	}

	if s.lock == nil {
		return errors.New("session not locked")
	}

	path := filepath.Join(s.dir, "draft.json")
	if input.Text == "" && len(input.Images) == 0 && len(remaining) == 0 {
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

	data, err := json.Marshal(savedDraft{Binding: s.Binding, Input: input, Remaining: remaining})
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

func (s *Session) LoadDrafts() (Input, []Input, error) {
	if s.dir == "" {
		return Input{}, nil, nil
	}

	path := filepath.Join(s.dir, "draft.json")

	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Input{}, nil, nil
	}

	if err != nil {
		return Input{}, nil, err
	}

	if !info.Mode().IsRegular() || info.Size() > draftLimit {
		return Input{}, nil, errors.New("invalid draft file")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Input{}, nil, err
	}

	var saved savedDraft
	if err := json.Unmarshal(data, &saved); err != nil {
		return Input{}, nil, err
	}

	if saved.Binding != s.Binding {
		return Input{}, nil, errors.New("draft belongs to another connection")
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
