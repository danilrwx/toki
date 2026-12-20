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
	Binding string
	Input   Input
}

const draftLimit = 64 << 20

// Drafts are private, local editor state, never journal entries or selections.
func (s *Session) SaveDraft(input Input) error {
	if s.dir == "" {
		return nil
	}

	if s.lock == nil {
		return errors.New("session not locked")
	}

	path := filepath.Join(s.dir, "draft.json")
	if input.Text == "" && len(input.Images) == 0 {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		return err
	}

	if s.Alias == "" {
		return errors.New("choose a model to save a draft")
	}

	data, err := json.Marshal(savedDraft{s.Binding, input})
	if err != nil {
		return err
	}

	if len(data) > draftLimit {
		return errors.New("draft exceeds 64 MiB")
	}

	if err := writePrivate(s.dir, "draft.json", data); err != nil {
		return err
	}

	if s.stored == 0 && !s.Saved() && len(s.Messages) == 1 {
		next := *s
		next.Title = "Draft"

		next.DraftOnly = true
		if err := next.save(); err != nil {
			return err
		}

		*s = next
	}

	return nil
}

func (s *Session) LoadDraft() (Input, error) {
	if s.dir == "" {
		return Input{}, nil
	}

	path := filepath.Join(s.dir, "draft.json")

	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Input{}, nil
	}

	if err != nil {
		return Input{}, err
	}

	if !info.Mode().IsRegular() || info.Size() > draftLimit {
		return Input{}, errors.New("invalid draft file")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Input{}, err
	}

	var saved savedDraft
	if err := json.Unmarshal(data, &saved); err != nil {
		return Input{}, err
	}

	if saved.Binding != s.Binding {
		return Input{}, errors.New("draft belongs to another connection")
	}

	return saved.Input, nil
}
