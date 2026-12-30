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
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// No text or base64 is copied to the checkpoint. Journal indexes are stable
// across append, resume and fork. An edited branch retains only its prefix.
type checkpointEntry struct {
	Index int   `json:"index"`
	Stale bool  `json:"stale,omitempty"`
	Calls []int `json:"calls,omitempty"`
}

func (s *Session) inheritCheckpoint(parent *Session) {
	s.ContextPaused = parent.ContextPaused

	s.DirectoryStart = min(parent.DirectoryStart, len(s.Messages))
	if parent.summaryEnd() <= len(s.Messages) {
		s.Summary = parent.Summary
	}

	s.PortableReplay = parent.PortableReplay
	for _, change := range parent.ModelChanges {
		if change.After <= len(s.Messages) {
			s.ModelChanges = append(s.ModelChanges, change)
		}
	}

	for _, f := range parent.Failures {
		if f.After <= len(s.Messages) {
			f.RetryOrigin = ""
			s.Failures = append(s.Failures, f)
		}
	}

	for _, e := range parent.Archived {
		if e.Index < len(s.Messages) {
			s.Archived = append(s.Archived, e)
		}
	}
}

// Include a digest so an edited branch can reuse an index without aliasing
// a previous result. The path never comes from model-supplied text.
func (e checkpointEntry) name(content string) string {
	sum := sha256.Sum256([]byte(content))
	return fmt.Sprintf("context-%d-%x.log", e.Index, sum[:8])
}

// Match by batch position as well as ID: providers can reuse IDs in later turns.
func assistantCheckpoint(messages []message, i int, replay bool) (checkpointEntry, bool) {
	m := messages[i]

	entry := checkpointEntry{Index: i}
	for j, c := range m.Calls {
		k := i + 1 + j
		if k >= len(messages) || messages[k].Role != "tool" || messages[k].CallID != c.ID {
			return entry, false
		}

		if len(c.Function.Arguments) >= 256 && archivableResult(messages[k]) {
			entry.Calls = append(entry.Calls, j)
		}
	}

	return entry, len(entry.Calls) > 0 || replay && slices.ContainsFunc(m.Items, reasoningItem)
}

func archivableResult(m message) bool {
	return m.Role == "tool" && (m.BashOK || m.MCPOK) && !strings.HasSuffix(strings.TrimSpace(m.Command), " # raw")
}

func reasoningItem(raw json.RawMessage) bool {
	var item struct{ Type string }
	return json.Unmarshal(raw, &item) == nil && item.Type == "reasoning"
}

func (e checkpointEntry) projectAssistant(m *message) {
	if len(e.Calls) > 0 {
		m.Calls = slices.Clone(m.Calls)
		for _, j := range e.Calls {
			fn := &m.Calls[j].Function

			fn.Arguments = `{"_archived":"/context restore"}`
			if fn.Name == "bash" {
				fn.Arguments = `{"command":"# Archived command; /context restore"}`
			}
		}
	}
	// Use portable replay for plain answers and tool batches. Mixed Responses
	// output needs the original interleaving of text and function calls.
	items := m.Items

	m.Items = nil
	if len(m.Calls) == 0 || m.Content == "" {
		return
	}

	j := 0

	for _, raw := range items {
		var item struct{ Type string }
		if json.Unmarshal(raw, &item) != nil || item.Type == "reasoning" {
			continue
		}

		if item.Type == "function_call" && j < len(m.Calls) {
			raw, _ = json.Marshal(responseCall(m.Calls[j]))

			j++
		}

		m.Items = append(m.Items, raw)
	}
}

// A projection only needs the journal and its metadata. It cannot own
// the session lock, write to storage, or consume an activity reservation.
func (s *Session) projectionCandidate() Session {
	return Session{sessionMeta: s.sessionMeta, Messages: s.Messages}
}

func (s *Session) projection() []message {
	// A summary already owns its shortened slice. Apply only checkpoints
	// in the retained suffix, translating their original journal indexes.
	messages := s.Messages
	// Keep old workspace instructions in the journal, not in the active prompt.
	if s.DirectoryStart > 0 && len(messages) > 0 {
		messages = slices.Clone(messages)

		messages[0].Content = prompt + "\nThe working directory changed. Earlier file and tool observations may no longer apply. Check the current workspace before making changes."
		for i := 1; i < min(s.DirectoryStart, len(messages)); i++ {
			if messages[i].Role == "system" {
				messages[i].Content = "[Previous workspace instructions omitted.]"
			}
		}
	}

	history := s.summarized(messages)
	end := s.summaryEnd()
	shift := len(s.Messages) - len(history)

	copied := s.Summary != nil

	var shots []screenshot
	if len(s.Archived) > 0 || end > 0 {
		shots = s.screenshots()
	}

	if end > 0 {
		count := 0

		for _, shot := range shots {
			if shot.index < end {
				count++
			}
		}

		if count > 0 {
			history[end-shift-1].Content += fmt.Sprintf("\n[Archived screenshot IDs: 1 to %d]", count)
		}
	}

	for _, e := range s.Archived {
		if e.Index < end || e.Index >= len(s.Messages) {
			continue
		}

		i := e.Index - shift
		if history[i].Role == "assistant" && len(e.Calls) == 0 && len(history[i].Items) == 0 {
			continue
		}

		if !copied {
			history = slices.Clone(history)
			copied = true
		}

		m := &history[i]
		switch {
		case m.Role == "assistant":
			e.projectAssistant(m)
		case m.ImageRef > 0:
			m.Images = nil
			m.Content = fmt.Sprintf("[Archived screenshot #%d]", m.ImageRef)
			m.ImageRef = 0
		case len(m.Images) > 0:
			if m.Role == "user" {
				first := slices.IndexFunc(shots, func(shot screenshot) bool { return shot.index == e.Index }) + 1

				m.Content += "\n[Archived earlier images in this chat. Use recall_image with a screenshot ID.]"
				for j, url := range m.Images {
					size := ""
					if w, h := screenshotSize(url); w > 0 {
						size = fmt.Sprintf(" · %d×%d", w, h)
					}

					m.Content += fmt.Sprintf("\n[Screenshot #%d%s]", first+j, size)
				}
			} else {
				m.Content += fmt.Sprintf("\n[%d earlier images in local journal; /context restore to include them]", len(m.Images))
			}

			m.Images = nil
		case m.Role == "tool":
			kind := "Archived result"
			if e.Stale {
				kind = "Outdated file read"
			}

			m.Content = fmt.Sprintf(`[%s: "$TOKI_OUTPUT/%s"]`, kind, e.name(m.Content))
			m.Command = ""
		}
	}

	// A recall records only the ID. Resolve it in this session, never from a
	// filename or model-supplied URL. Do not change the original tool record.
	for i, m := range history {
		if m.Role != "tool" || m.ImageRef <= 0 || len(m.Images) > 0 {
			continue
		}
		// A full restore already includes the user attachment.
		if m.ImageRef > len(shots) || !shots[m.ImageRef-1].archived || shots[m.ImageRef-1].index >= i+shift {
			continue
		}

		if !copied {
			history = slices.Clone(history)
			copied = true
		}

		history[i].Images = []string{shots[m.ImageRef-1].url}
	}

	return requestHistory(history)
}

// Only compare a single literal, project-local cat operand. Never evaluate
// command text, follow it outside the root, or open special files.
func catPath(command string) string {
	name, ok := strings.CutPrefix(strings.TrimSpace(command), "cat ")

	name = strings.TrimPrefix(strings.TrimPrefix(name, "-- "), "./")
	if !ok || !fs.ValidPath(name) || strings.HasPrefix(name, "-") || strings.ContainsAny(name, " \t\r\n$`\\\"'<>*?[]{}|&;()~") {
		return ""
	}

	return name
}

func staleRead(root *os.Root, m message) bool {
	if root == nil || !m.BashOK {
		return false
	}

	name := catPath(m.Command)
	if name == "" {
		return false
	}

	previous, ok := strings.CutPrefix(m.Content, "exit 0\n")
	if !ok || strings.Contains(previous, "$TOKI_OUTPUT/") || strings.ContainsRune(previous, '�') {
		return false
	}

	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return true
	}

	if err != nil || !info.Mode().IsRegular() {
		return false
	}

	if info.Size() != int64(len(previous)) {
		return true
	}

	f, err := root.Open(name)
	if err != nil {
		return false
	}

	defer func() { _ = f.Close() }()

	current, err := io.ReadAll(io.LimitReader(f, int64(len(previous))+1))

	return err == nil && !bytes.Equal(current, []byte(previous))
}

// Keep complete recent turns, even when they contain many tool calls.
func (a *Agent) candidates(level pressure) []checkpointEntry {
	s := a.session

	keep := a.contextPolicy.KeepTurns
	if keep == 0 {
		keep = 2
	}

	end := 0

	for i := len(s.Messages) - 1; i >= 0; i-- {
		if s.Messages[i].Role == "user" {
			keep--
			if keep == 0 {
				end = i
				break
			}
		}
	}

	// Emergency mode may shorten older tool batches inside a long turn,
	// never the last tool batch or images in the protected turns.
	imageEnd := end

	if level == emergency {
		i := len(s.Messages)
		for i > 0 && s.Messages[i-1].Role == "user" {
			i--
		}

		for i > 0 && s.Messages[i-1].Role == "tool" {
			i--
		}

		if i > 0 && s.Messages[i-1].Role == "assistant" {
			i--
		}

		end = max(end, i)
	}

	if end == 0 {
		return nil
	}

	var root *os.Root
	if s.paths.cwd != "" {
		root, _ = os.OpenRoot(s.paths.cwd)
		if root != nil {
			defer func() { _ = root.Close() }()
		}
	}

	hidden := make(map[int]bool, len(s.Archived))
	for _, e := range s.Archived {
		hidden[e.Index] = true
	}

	origin := a.replayOrigin()

	var candidates []checkpointEntry

	for i, m := range s.Messages[:end] {
		if i < s.summaryEnd() || hidden[i] {
			continue
		}

		if len(m.Images) > 0 || m.ImageRef > 0 {
			if i < imageEnd {
				candidates = append(candidates, checkpointEntry{Index: i})
			}

			continue
		}

		if m.Role == "assistant" {
			replay := a.provider.Responses && !a.foreignReplay(m, origin)
			if entry, ok := assistantCheckpoint(s.Messages[:end], i, replay); ok {
				candidates = append(candidates, entry)
			}

			continue
		}

		if !archivableResult(m) {
			continue
		}

		stale := staleRead(root, m)
		if len(m.Content) >= 2048 || (stale || level >= force) && len(m.Content) >= 256 {
			candidates = append(candidates, checkpointEntry{Index: i, Stale: stale})
		}
	}

	return candidates
}

// Materialize exact results before publishing any pointers. Recreate missing
// artifacts from the journal on resume. Never replay a command to recover one.
func (s *Session) materialize(entries []checkpointEntry) error {
	for _, e := range entries {
		if e.Index < 0 || e.Index >= len(s.Messages) {
			return errors.New("invalid context checkpoint index")
		}

		m := s.Messages[e.Index]
		if m.Role == "assistant" {
			for _, j := range e.Calls {
				if j < 0 || j >= len(m.Calls) {
					return errors.New("invalid context checkpoint call")
				}
			}

			continue
		}

		if (m.Role == "user" || m.Role == "tool") && (len(m.Images) > 0 || m.ImageRef > 0) {
			continue
		}

		if m.Role != "tool" || (!m.BashOK && !m.MCPOK) {
			return errors.New("invalid context checkpoint result")
		}

		dir := filepath.Join(s.dir, "output")

		path := filepath.Join(dir, e.name(m.Content))
		if info, err := os.Lstat(path); err == nil {
			if !info.Mode().IsRegular() || info.Size() != int64(len(m.Content)) {
				return fmt.Errorf("context archive conflict: %s", e.name(m.Content))
			}

			existing, err := os.ReadFile(path)
			if err != nil {
				return err
			}

			if string(existing) != m.Content {
				return fmt.Errorf("context archive changed: %s", e.name(m.Content))
			}

			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}

		if err := writePrivate(dir, e.name(m.Content), []byte(m.Content)); err != nil {
			return err
		}
	}

	return nil
}

// ArchivedCount includes opaque replay items whose token cost is unknown.
func (a *Agent) ArchivedCount() int { return len(a.session.Archived) }

func (a *Agent) Compact(manual bool) (int, error) {
	level := a.contextPolicy.pressure(a.session.contextSize())
	if manual {
		level = force
	} else if a.session.ContextPaused {
		return 0, nil
	}

	return a.compact(level, a.session.contextSize(), manual)
}

func (a *Agent) compact(level pressure, used int, explicit bool) (int, error) {
	s := a.session
	if level == skip || !s.Saved() {
		return 0, nil
	}

	entries := a.candidates(level)
	if len(entries) == 0 {
		return 0, nil
	}

	next := s.projectionCandidate()
	next.Archived = append(slices.Clone(s.Archived), entries...)
	next.Compactions++

	saving := estimateTokens(s.projection()) - estimateTokens(next.projection())
	// Do not invalidate an entire cached prefix to reclaim a handful of
	// recent results. Only a user command or a rejected request can bypass this.
	// Removing opaque reasoning alone has no measurable text delta.
	if saving < 0 || !explicit && saving < max(1, used-used/2) {
		return 0, nil
	}

	if level == economic && !a.worthCompacting(saving) {
		return 0, nil
	}

	if err := s.materialize(entries); err != nil {
		return 0, err
	}

	// During a turn only publish the projection with the next normal
	// checkpoint. Never commit an unsent user prompt or an incomplete batch.
	if len(s.Messages) > s.stored {
		a.usageMu.Lock()
		s.Archived = next.Archived
		s.Compactions = next.Compactions
		s.ContextTokens = max(1, s.contextSize()-saving)
		s.Estimated = true
		a.usageMu.Unlock()
	} else if err := a.commitProjection(&next, -saving); err != nil {
		return 0, err
	}

	return saving, nil
}

func (a *Agent) RestoreContext() error {
	next := a.session.projectionCandidate()
	next.Summary = nil
	next.Archived = nil
	next.ContextPaused = true

	return a.commitProjection(&next, estimateTokens(next.projection())-estimateTokens(a.session.projection()))
}

func (a *Agent) ResumeCompaction() error {
	next := a.session.projectionCandidate()
	next.ContextPaused = false

	return a.commitProjection(&next, 0)
}

func (a *Agent) commitProjection(next *Session, delta int) error {
	if next.Summary != a.session.Summary || delta != 0 || len(next.Archived) != len(a.session.Archived) {
		next.ContextTokens = next.contextSize() + delta
		if next.ContextTokens <= 0 || next.Summary != a.session.Summary {
			next.ContextTokens = estimateTokens(next.projection())
		}

		next.Estimated = true
	}

	if a.session.Saved() {
		if err := a.session.commit(&next.sessionMeta); err != nil {
			return err
		}
	}

	a.usageMu.Lock()
	a.projected = 0
	a.session.Summary = next.Summary
	a.session.Archived = next.Archived
	a.session.Compactions = next.Compactions
	a.session.ContextPaused = next.ContextPaused
	a.session.ContextTokens = next.ContextTokens
	a.session.Estimated = next.Estimated
	a.session.Offset = next.Offset
	a.usageMu.Unlock()
	a.idle = idleBudget{}

	return nil
}

// Compare a potential cold request after compaction with a warm one before
// it. Without rates, compare uncached tokens; missing counters are unknown.
func (a *Agent) worthCompacting(saving int) bool {
	sample := a.session.Cache
	if sample.Input == 0 {
		return false
	}

	if p := a.model.Prices.rate(sample.Input); p != nil && !p.Reference && p.Input > 0 && p.Cached != nil && *p.Cached >= 0 {
		cold := a.model.Prices.rate(max(0, sample.Input-saving))
		return float64(max(0, sample.Input-saving))*cold.Input < float64(sample.Input-sample.Read)*p.Input+float64(sample.Read)*(*p.Cached)
	}

	return saving > sample.Read
}

func (a *Agent) shrink(level pressure, used int, rejected bool) (int, error) {
	before := len(a.session.Archived)

	saved, err := a.compact(level, used, rejected)
	if err != nil {
		return 0, fmt.Errorf("context checkpoint: %w", err)
	}

	if len(a.session.Archived) > before {
		after := max(1, used-saved)

		a.usageMu.Lock()
		a.projected = after
		a.usageMu.Unlock()

		if a.emit != nil {
			a.emit(ToolEvent{Compacted: &Compaction{Before: used, After: after, Items: len(a.session.Archived) - before}})
		}
	}

	return saved, nil
}
