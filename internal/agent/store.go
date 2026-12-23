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
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A durable commit is independent of which chat the user selected.
// A failed metadata write leaves the old journal offset authoritative.
type sessionStore interface {
	commit(*Session, *sessionMeta) error
	activate(*Session, activity) error
}

type fileStore struct{}

// Metadata changes are copy-on-write. Callers replace slices rather than
// mutating their backing arrays. Only publish the new metadata after commit.
func (s *Session) updateMeta(next sessionMeta) error {
	if err := s.commit(&next); err != nil {
		return err
	}

	s.sessionMeta = next

	return nil
}

func (s *Session) changePreference(next sessionMeta) error {
	if s.stored > 0 || s.Saved() {
		return s.updateMeta(next)
	}

	s.sessionMeta = next

	return nil
}

func (s *Session) save() error { return s.commit(&s.sessionMeta) }

func (s *Session) commit(next *sessionMeta) error {
	if s.store != nil {
		return s.store.commit(s, next)
	}

	return fileStore{}.commit(s, next)
}

// A diagnostic from a rolled-back prompt selects only a new conversation.
func (s *Session) saveDiagnostic(cause error) error {
	if s.Title == "" && !s.HasTurns() {
		s.Title = "Failed request"
	}

	s.noteFailure("", cause)

	if !s.DraftOnly && (s.stored > 0 || s.Saved()) {
		return s.save()
	}

	return s.saveTurn()
}

// Publish only the first durable checkpoint of a turn.
func (s *Session) saveTurn() error {
	first := s.stored == 0 && !s.Saved()
	if err := s.save(); err != nil {
		return err
	}

	if s.pendingActivity.order != 0 {
		activity := s.pendingActivity
		s.finishActivity()

		// The journal is committed. A failed index update must not turn a
		// completed answer into a retry or interrupt a committed tool batch.
		s.selectionErr = s.publish(activity)

		return nil
	}

	if first && s.childID == 0 {
		return s.activateAt(time.Now())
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

	// Older chat files embedded messages instead of a journal offset.
	var disk struct {
		sessionMeta
		Messages []message `json:"messages"`
	}
	if err = json.Unmarshal(data, &disk); err != nil {
		return err
	}

	s.sessionMeta, s.Messages = disk.sessionMeta, disk.Messages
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
			if c.ID == s.Active || slices.Contains(s.ActiveGroup, c.ID) {
				text = "Outcome unknown: interrupted during execution. Verify effects before any retry."
			}

			s.Messages = append(s.Messages, message{Role: "tool", CallID: c.ID, Content: text})
		}
	}

	s.Messages = append(s.Messages, message{Role: "assistant", Content: interruptedReply})
	s.Running = false
	s.Active = ""
	s.ActiveGroup = nil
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

func (fileStore) commit(s *Session, next *sessionMeta) error {
	if s.dir == "" {
		return nil
	}

	if s.lock == nil {
		return errors.New("session not locked")
	}

	meta := *next
	if meta.DraftOnly && (s.HasTurns() || len(s.Failures) > 0) {
		meta.DraftOnly = false
		if meta.Title == "Draft" {
			meta.Title = ""
			if !s.HasTurns() {
				meta.Title = "Failed request"
			}
		}
	}

	if meta.Title == "" {
		for _, m := range s.Messages {
			if m.Role == "user" {
				meta.Title = promptTitle(m.Content)
				break
			}
		}
	}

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

	if next.Title != meta.Title {
		next.Title = meta.Title
	}

	if next.DraftOnly != meta.DraftOnly {
		next.DraftOnly = meta.DraftOnly
	}

	next.Offset = meta.Offset
	s.stored = len(s.Messages)

	return nil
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
	n, _ := readOrder(filepath.Join(root, "activity-seq"))
	if id := selectionPointer(root, n); id != "" {
		return id, nil
	}

	return recoverSelection(root)
}

func pointerID(root string) string {
	path := filepath.Join(root, "latest")

	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64 {
		return ""
	}

	data, err := os.ReadFile(path)

	id := string(data)
	if err != nil || !validID(id) || !savedDirectory(filepath.Join(root, id)) {
		return ""
	}

	return id
}

// A restored pair of root files can agree on a stale number. Verify the
// reservation's identity as well as the independently stored order.
func selectionPointer(root string, n uint64) string {
	if n == 0 {
		return ""
	}

	id := pointerID(root)
	if id == "" {
		return ""
	}

	seq, err := os.Lstat(filepath.Join(root, "activity-seq"))
	if err != nil || !seq.Mode().IsRegular() {
		return ""
	}

	hint, err := os.Lstat(filepath.Join(root, id, ".activity-link"))
	if err != nil || !os.SameFile(seq, hint) {
		return ""
	}

	if order, err := readOrder(filepath.Join(root, id, "selected")); err != nil || order != n {
		return ""
	}

	return id
}

func recoverSelection(root string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	var (
		best, legacy       string
		order              uint64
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
		if err == nil && mark.Mode().IsRegular() {
			n, _ := readOrder(filepath.Join(dir, "selected"))
			if n > order || n == order && mark.ModTime().After(selected) {
				best, order, selected = entry.Name(), n, mark.ModTime()
			}

			continue
		}

		// Only pre-marker conversations participate in legacy recovery.
		legacyCandidate := Session{dir: dir}
		if best == "" && meta.ModTime().After(modified) && legacyCandidate.loadMeta() == nil && !legacyCandidate.DraftOnly && legacyCandidate.ImportID == "" {
			legacy, modified = entry.Name(), meta.ModTime()
		}
	}

	// Old selections had no sequence. When none of the chats has an
	// ordered marker, the explicit pointer takes precedence over wall time.
	if order == 0 {
		if id := pointerID(root); id != "" {
			candidate := Session{dir: filepath.Join(root, id)}
			if candidate.loadMeta() == nil && !candidate.DraftOnly {
				return id, nil
			}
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
	return writePrivateFileAt(dir, name, time.Time{}, write)
}

func writePrivateFileAt(dir, name string, at time.Time, write func(io.Writer) error) error {
	f, err := os.CreateTemp(dir, ".session-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()

	writeErr := write(f)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}

	if !at.IsZero() {
		if err := os.Chtimes(f.Name(), at, at); err != nil {
			return err
		}
	}

	return os.Rename(f.Name(), filepath.Join(dir, name))
}
