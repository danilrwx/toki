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
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

type Summary struct {
	Project, Directory        string `json:"-"`
	ImportID                  string `json:"-"`
	route                     referenceRoute
	Pinned, Running, Draft    bool
	Total                     Usage
	ID, Alias, Title, Parent  string
	RecapText, SuggestedTitle string      `json:"-"`
	OriginalTitle             string      `json:"-"`
	TitleSource               TitleSource `json:"-"`
	Updated                   time.Time
	Current                   bool
	dir                       string
}

// RecentPrompts walks committed inputs newest first. The caller can stop
// as soon as the history picker has enough distinct messages.
func (summary Summary) RecentPrompts(yield func(string) bool) {
	saved := Session{dir: summary.dir}
	if saved.loadMeta() != nil {
		return
	}

	if saved.Offset == 0 {
		for _, m := range slices.Backward(saved.Messages) {
			if m.Role == "user" && !m.LocalBash && !yield(m.Content) {
				return
			}
		}

		return
	}

	f, err := os.Open(filepath.Join(saved.dir, "messages.jsonl"))
	if err != nil {
		return
	}

	defer func() { _ = f.Close() }()

	recentPrompts(f, saved.Offset, yield)
}

// Read backwards in blocks. Retry a partial first line in the next block;
// grow the window only if one JSON record spans the entire block.
func recentPrompts(r io.ReaderAt, end int64, yield func(string) bool) {
	buf := make([]byte, min(end, 32<<10))
	for end > 0 {
		start := max(0, end-int64(len(buf)))

		block := buf[:end-start]
		if _, err := r.ReadAt(block, start); err != nil {
			return
		}

		for len(block) > 0 {
			i := bytes.LastIndexByte(block, '\n')
			if i < 0 && start > 0 {
				break
			}

			line := bytes.TrimSpace(block[i+1:])
			block = block[:max(i, 0)]

			if len(line) == 0 {
				continue
			}

			var m struct {
				Role, Content string
				LocalBash     bool `json:"local_bash"`
			}
			if json.Unmarshal(line, &m) != nil {
				return
			}

			if m.Role == "user" && !m.LocalBash && !yield(m.Content) {
				return
			}
		}

		next := start + int64(len(block))
		if next == end {
			buf = make([]byte, min(end, 2*int64(len(buf))))
		}

		end = next
	}
}

func (s *Session) List() ([]Summary, error) {
	root := s.root

	dirs, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var list []Summary

	for _, dir := range dirs {
		if !dir.IsDir() || !validID(dir.Name()) {
			continue
		}

		path := filepath.Join(root, dir.Name())

		updated, err := sessionUpdated(path)
		if err != nil {
			continue
		}

		saved := Session{dir: path}
		if saved.loadMeta() != nil || saved.Alias == "" && !saved.NeedsImportModel() || saved.emptyDraft() {
			continue
		}

		if saved.NeedsImportModel() {
			saved.Alias = "imported"
		}

		if saved.restoreTitle() != nil {
			if saved.Title == "" || PossibleSecret(saved.Title) {
				continue
			}
		}

		if saved.Title != "" || saved.Digest != nil || saved.Offset > 0 || saved.HasTurns() {
			title := saved.DisplayTitle()

			item := Summary{
				Project: s.paths.project, Directory: saved.Directory,
				ImportID: saved.ImportID, route: s.routeFrom(&saved), dir: saved.dir,
				ID: dir.Name(), Alias: saved.Alias, Parent: saved.Parent, Updated: updated,
				Title: title.Text, TitleSource: title.Source, OriginalTitle: saved.originalTitle(),
				Pinned: saved.Pinned, Running: saved.Running, Draft: saved.DraftOnly,
				Total: saved.Total, Current: dir.Name() == s.ID(),
			}
			if item.Directory == "" {
				item.Directory = item.Project
			}

			if d := saved.Digest; d != nil {
				item.RecapText, item.SuggestedTitle = d.Text, d.listTitle()
			}

			list = append(list, item)
		}
	}

	slices.SortStableFunc(list, func(a, b Summary) int { return b.Updated.Compare(a.Updated) })

	return list, nil
}

// Usage reads only the committed metadata; it does not lock or activate the chat.
func (summary Summary) Usage() (Usage, error) {
	s := Session{dir: summary.dir}
	err := s.loadMeta()

	return s.Total, err
}

// RemoveSaved removes only an unlocked session in this project. Detach it
// before removing its contents so no new process can open it midway through.
func (s *Session) RemoveSaved(id string) error {
	_, err := s.removeSaved(id, time.Time{})
	return err
}

// PruneSaved rechecks selection time under the same lock used for deletion.
func (s *Session) PruneSaved(id string, cutoff time.Time) (bool, error) {
	if cutoff.IsZero() {
		return false, errors.New("prune needs a cutoff")
	}

	return s.removeSaved(id, cutoff)
}

func sessionUpdated(dir string) (time.Time, error) {
	info, err := os.Lstat(filepath.Join(dir, "session.json"))
	if err != nil {
		return time.Time{}, err
	}

	if !info.Mode().IsRegular() {
		return time.Time{}, errors.New("invalid session metadata")
	}

	if selected, err := os.Lstat(filepath.Join(dir, "selected")); err == nil && selected.Mode().IsRegular() {
		info = selected
	} else if draft, err := os.Lstat(filepath.Join(dir, "draft.json")); err == nil && draft.Mode().IsRegular() && draft.ModTime().After(info.ModTime()) {
		// A draft-only chat has no selection. Edits replace only draft.json.
		saved := Session{dir: dir}
		if saved.loadMeta() == nil && saved.DraftOnly {
			info = draft
		}
	}

	return info.ModTime(), nil
}

func (s *Session) removeSaved(id string, cutoff time.Time) (bool, error) {
	if s.root == "" || !validID(id) {
		return false, errors.New("invalid session ID")
	}

	dir := filepath.Join(s.root, id)
	if !savedDirectory(dir) {
		return false, errors.New("saved session not found in this directory")
	}

	victim := Session{dir: dir}
	if err := victim.acquire(); err != nil {
		return false, err
	}
	defer victim.Close()

	if !cutoff.IsZero() {
		updated, err := sessionUpdated(dir)
		if err != nil {
			return false, err
		}

		if !updated.Before(cutoff) {
			return false, nil
		}
	}

	trash, err := os.MkdirTemp(s.root, ".removed-")
	if err != nil {
		return false, err
	}

	if err := os.Rename(dir, filepath.Join(trash, "session")); err != nil {
		_ = os.Remove(trash)
		return false, err
	}

	return true, os.RemoveAll(trash)
}

// Rename changes metadata only. It must not publish a blank chat or select it.
func (s *Session) Rename(title string) error {
	if !s.HasTranscript() && s.Offset == 0 {
		return errors.New("send a message before naming this session")
	}

	title = strings.Join(strings.Fields(title), " ")
	if title == "" || len(title) > 512 || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return errors.New("expected a title of 1–512 bytes without control characters")
	}

	next := s.sessionMeta
	next.OriginalTitle = s.originalTitle()
	next.Title = title
	next.ManualTitle = new(true)

	return s.updateMeta(next)
}

// editListing changes only saved metadata. In particular it does not recover
// an interrupted turn, activate the chat or move its selection timestamp.
func (s *Session) editListing(id string, change func(*Session) error) error {
	if s.root == "" || !validID(id) {
		return errors.New("invalid session ID")
	}

	if s.ID() == id && s.lock != nil {
		return change(s)
	}

	saved := &Session{root: s.root, dir: filepath.Join(s.root, id), store: s.store}
	if err := saved.acquire(); err != nil {
		return err
	}
	defer saved.Close()

	if err := saved.loadMeta(); err != nil {
		return err
	}

	if err := saved.restoreTitle(); err != nil {
		return err
	}

	return change(saved)
}

func (s *Session) RenameSaved(id, title string) error {
	return s.editListing(id, func(saved *Session) error { return saved.Rename(title) })
}

func (s *Session) TogglePin(id string) error {
	return s.editListing(id, func(saved *Session) error {
		next := saved.sessionMeta
		next.Pinned = !next.Pinned

		return saved.updateMeta(next)
	})
}
