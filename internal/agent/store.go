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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// A durable commit is independent of which chat the user selected.
// A failed metadata write leaves the old journal offset authoritative.
type sessionStore interface {
	commit(*Session) error
	activate(*Session, time.Time) error
}

type fileStore struct{}

func (s *Session) save() error {
	if s.store != nil {
		return s.store.commit(s)
	}

	return fileStore{}.commit(s)
}

func (s *Session) activate() error { return s.activateAt(time.Now()) }

func (s *Session) activateAt(at time.Time) error {
	if s.dir != "" && s.lock == nil {
		return errors.New("session not locked")
	}

	if s.store != nil {
		return s.store.activate(s, at)
	}

	if s.dir == "" {
		return nil
	}

	return fileStore{}.activate(s, at)
}

// Publish activity once, never on a later tool checkpoint or background save.
func (s *Session) saveTurn() error {
	first := s.stored == 0 && !s.Saved()
	if err := s.save(); err != nil {
		return err
	}

	if !s.pendingActivity.IsZero() {
		at := s.pendingActivity
		s.pendingActivity = time.Time{}

		return s.activateAt(at)
	}

	if first {
		return s.activate()
	}

	return nil
}

func (s *Session) HasTurns() bool { return len(s.Messages) > 1 }

// session.json is the commit pointer. Ignore any uncommitted tail left by a
// crash between writing the journal and replacing the metadata. Legacy inline
// messages are migrated at the next successful checkpoint.
func (s *Session) loadMeta() error {
	data, err := os.ReadFile(filepath.Join(s.dir, "session.json"))
	if err != nil {
		return err
	}

	if err = json.Unmarshal(data, s); err != nil {
		return err
	}

	if s.Offset < 0 || (s.Offset > 0 && len(s.Messages) > 0) {
		return errors.New("invalid journal offset")
	}

	return nil
}

// Read only committed messages. Menu lookups may stop at the first prompt.
func (s *Session) scan(visit func(message) bool) error {
	if s.Offset == 0 {
		for _, m := range s.Messages {
			if !visit(m) {
				break
			}
		}

		return nil
	}

	f, err := os.Open(filepath.Join(s.dir, "messages.jsonl"))
	if err != nil {
		return err
	}

	defer func() { _ = f.Close() }()

	r := &io.LimitedReader{R: f, N: s.Offset}
	dec := json.NewDecoder(r)

	for {
		var m message

		err := dec.Decode(&m)
		if err == io.EOF {
			break
		}

		if err != nil {
			return err
		}

		if !visit(m) {
			return nil
		}
	}

	if r.N != 0 {
		return io.ErrUnexpectedEOF
	}

	return nil
}

func (s *Session) load() error {
	if err := s.loadMeta(); err != nil {
		return err
	}

	if s.Offset > 0 {
		err := s.scan(func(m message) bool { s.Messages = append(s.Messages, m); return true })
		if err != nil {
			return err
		}

		s.stored = len(s.Messages)
	}

	if s.Summary != nil && (s.summaryEnd() < 2 || s.summaryEnd() > len(s.Messages) || s.Summary.Text == "" || s.summaryEnd() < len(s.Messages) && s.Messages[s.summaryEnd()].Role == "tool") {
		return errors.New("invalid context summary")
	}

	if s.Running {
		s.interrupt()
	}

	return nil
}

const interruptedReply = "[Turn interrupted. Check prior actions before continuing.]"

// Never replay a tool. An intent without a result has an unknown outcome;
// subsequent calls in the same batch were never started.
func (s *Session) interrupt() {
	n := len(s.Messages)
	for n > 0 && s.Messages[n-1].Role == "tool" {
		n--
	}

	if n > 0 {
		for i, c := range s.Messages[n-1].Calls {
			if i < len(s.Messages)-n {
				continue
			}

			text := "Skipped: turn interrupted before execution."
			if c.ID == s.Active {
				text = "Outcome unknown: interrupted during execution. Verify effects before any retry."
			}

			s.Messages = append(s.Messages, message{Role: "tool", CallID: c.ID, Content: text})
		}
	}

	s.Messages = append(s.Messages, message{Role: "assistant", Content: interruptedReply})
	s.Running = false
	s.Active = ""
}

func (s *Session) checkpoint(active string) error {
	s.Running = true

	s.Active = active
	if err := s.saveTurn(); err != nil {
		// Execution never started if its intent could not be committed.
		s.Active = ""
		return err
	}

	return nil
}

func promptTitle(text string) string {
	// Keep metadata small even for pasted files.
	for i := range text {
		if i >= 512 {
			text = text[:i] + "…"
			break
		}
	}

	return strings.Join(strings.Fields(text), " ")
}

func (s *Session) readTitle() error {
	return s.scan(func(m message) bool {
		if m.Role != "user" {
			return true
		}

		s.Title = promptTitle(m.Content)

		return false
	})
}

func (fileStore) commit(s *Session) error {
	if s.dir == "" {
		return nil
	}

	if s.lock == nil {
		return errors.New("session not locked")
	}

	if s.DraftOnly && (s.HasTurns() || len(s.Failures) > 0) {
		s.DraftOnly = false
		if s.Title == "Draft" {
			s.Title = ""
			if !s.HasTurns() {
				s.Title = "Failed request"
			}
		}
	}

	if s.Title == "" {
		for _, m := range s.Messages {
			if m.Role == "user" {
				s.Title = promptTitle(m.Content)
				break
			}
		}
	}

	meta := *s

	meta.Messages = nil
	if len(s.Messages) > s.stored {
		offset, err := s.appendJournal()
		if err != nil {
			return err
		}

		meta.Offset = offset
	}

	data, err := json.Marshal(&meta)
	if err != nil {
		return err
	}

	if err = writePrivate(s.dir, "session.json", data); err != nil {
		return err
	}

	s.Offset = meta.Offset
	s.stored = len(s.Messages)

	return nil
}

func (fileStore) activate(s *Session, at time.Time) error {
	// Serialize only marker publication across windows, not the turn itself.
	root, err := os.Open(s.root)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	if err := syscall.Flock(int(root.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer func() { _ = syscall.Flock(int(root.Fd()), syscall.LOCK_UN) }()

	id, err := latestID(s.root)
	if err != nil && !errors.Is(err, ErrNoSession) {
		return err
	}

	newer := false

	if id != "" {
		marker, err := os.Lstat(filepath.Join(s.root, id, "selected"))

		newer = err == nil && marker.ModTime().After(at)
		if newer && id == s.ID() {
			return nil
		}
	}

	// An independent user-activity marker survives a lost index. Never use
	// the journal mtime for ordering once a marker is available: idle writes
	// are not user selections.
	markerErr := writePrivate(s.dir, "selected", nil)
	if markerErr == nil {
		// Creation timestamps may be rounded to an entire filesystem clock tick.
		markerErr = os.Chtimes(filepath.Join(s.dir, "selected"), at, at)
	}

	if newer {
		return markerErr
	}

	err = writePrivate(s.root, "latest", []byte(s.ID()))
	if err == nil {
		return nil
	}

	if markerErr == nil {
		if id, _ := latestID(s.root); id == s.ID() {
			return nil
		}
	}

	return fmt.Errorf("chat %s saved, but selection failed: %w", s.ID(), errors.Join(err, markerErr))
}

func (s *Session) appendJournal() (int64, error) {
	f, err := os.OpenFile(filepath.Join(s.dir, "messages.jsonl"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()

	if err = f.Truncate(s.Offset); err != nil {
		return 0, err
	}

	if _, err = f.Seek(s.Offset, io.SeekStart); err != nil {
		return 0, err
	}

	enc := json.NewEncoder(f)
	for _, msg := range s.Messages[s.stored:] {
		if err = enc.Encode(msg); err != nil {
			return 0, err
		}
	}

	if err = f.Sync(); err != nil {
		return 0, err
	}

	return f.Seek(0, io.SeekCurrent)
}

// latestID recovers a missing, damaged or stale pointer without opening any
// journals. A locked chat is still the requested chat, never a reason to
// silently select another one. Legacy directories have no selection marker.
func latestID(root string) (string, error) {
	// The common case is a single pointer lookup, even for thousands of chats.
	pointer := filepath.Join(root, "latest")
	if stat, err := os.Lstat(pointer); err == nil && stat.Mode().IsRegular() && stat.Size() <= 64 {
		data, err := os.ReadFile(pointer)
		if err != nil {
			return "", err
		}

		id := string(data)
		if validID(id) && savedDirectory(filepath.Join(root, id)) {
			return id, nil
		}
	}

	entries, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	var (
		best, legacy       string
		selected, modified time.Time
	)

	for _, entry := range entries {
		if !entry.IsDir() || !validID(entry.Name()) {
			continue
		}

		dir := filepath.Join(root, entry.Name())

		meta, err := os.Lstat(filepath.Join(dir, "session.json"))
		if err != nil || !meta.Mode().IsRegular() {
			continue
		}

		mark, err := os.Lstat(filepath.Join(dir, "selected"))
		if err == nil && mark.Mode().IsRegular() && mark.ModTime().After(selected) {
			best, selected = entry.Name(), mark.ModTime()
		}

		// Only pre-marker conversations participate in legacy recovery.
		legacyCandidate := Session{dir: dir}
		if meta.ModTime().After(modified) && legacyCandidate.loadMeta() == nil && !legacyCandidate.DraftOnly {
			legacy, modified = entry.Name(), meta.ModTime()
		}
	}

	if best != "" {
		return best, nil
	}

	if legacy != "" {
		return legacy, nil
	}

	return "", ErrNoSession
}

func savedDirectory(dir string) bool {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}

	meta, err := os.Lstat(filepath.Join(dir, "session.json"))

	return err == nil && meta.Mode().IsRegular()
}

func writePrivate(dir, name string, data []byte) error {
	return writePrivateFile(dir, name, func(w io.Writer) error { _, err := w.Write(data); return err })
}

func writePrivateFile(dir, name string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(dir, ".session-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()

	writeErr := write(f)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}

	return os.Rename(f.Name(), filepath.Join(dir, name))
}
