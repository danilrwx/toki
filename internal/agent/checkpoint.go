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
	"strconv"
	"strings"
)

// Zero value is automatic. Explicit YAML 0 keeps the old disabled behavior.
type Budget int

const (
	AutoBudget     Budget = 0
	DisabledBudget Budget = -1
)

func (b *Budget) UnmarshalText(text []byte) error {
	switch string(text) {
	case "auto":
		*b = AutoBudget
	case "0", "off":
		*b = DisabledBudget
	default:
		n, err := strconv.Atoi(string(text))
		if err != nil || n <= 0 {
			return errors.New("context.budget: expected auto, off or a positive token count")
		}

		*b = Budget(n)
	}

	return nil
}

func (b Budget) String() string {
	switch b {
	case AutoBudget:
		return "auto"
	case DisabledBudget:
		return "off"
	default:
		return strconv.Itoa(int(b))
	}
}

type ContextPolicy struct {
	Extended      *bool  `yaml:"extended"`
	StandardLimit int    `yaml:"-"`
	Budget        Budget `yaml:"budget"`
	KeepTurns     int    `yaml:"keep_turns"`
	Window        int    `yaml:"-"`
}

func (p ContextPolicy) AllowsExtended() bool { return p.Extended == nil || *p.Extended }

// A safety margin covers message framing, tools and uncertainty in the tail.
// This is an estimate, not a server-enforced token ceiling.
func (p ContextPolicy) exceedsStandard(input int) bool {
	return !p.AllowsExtended() && p.StandardLimit > 0 && input > p.StandardLimit-p.StandardLimit/20
}

func (p ContextPolicy) Validate() error {
	if p.Budget < DisabledBudget || p.KeepTurns < 0 {
		return errors.New("invalid context budget or negative keep_turns")
	}

	return nil
}
func (a *Agent) SetContextPolicy(p ContextPolicy) { a.contextPolicy = p }

// No text or base64 is copied to the checkpoint. Journal indexes are stable
// across append, resume and fork. An edited branch retains only its prefix.
type checkpointEntry struct {
	Index int   `json:"index"`
	Stale bool  `json:"stale,omitempty"`
	Calls []int `json:"calls,omitempty"`
}

func (s *Session) inheritCheckpoint(parent *Session) {
	s.ContextPaused = parent.ContextPaused

	s.PortableReplay = parent.PortableReplay
	for _, change := range parent.ModelChanges {
		if change.After <= len(s.Messages) {
			s.ModelChanges = append(s.ModelChanges, change)
		}
	}

	for _, f := range parent.Failures {
		if f.After <= len(s.Messages) {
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

func (s *Session) projection() []message {
	if len(s.Archived) == 0 {
		return requestHistory(s.Messages)
	}

	history := slices.Clone(s.Messages)
	for _, e := range s.Archived {
		if e.Index < 0 || e.Index >= len(history) {
			continue
		}

		m := &history[e.Index]
		switch m.Role {
		case "assistant":
			e.projectAssistant(m)
		case "user":
			m.Content += fmt.Sprintf("\n[%d earlier images in local journal; /context restore to include them]", len(m.Images))
			m.Images = nil
		case "tool":
			kind := "Archived result"
			if e.Stale {
				kind = "Outdated file read"
			}

			m.Content = fmt.Sprintf(`[%s: "$TOKI_OUTPUT/%s"]`, kind, e.name(m.Content))
			m.Command = ""
		}
	}

	return requestHistory(history)
}

// Only compare a single literal, project-local cat operand. Never evaluate
// command text, follow it outside the root, or open special files.
func staleRead(root *os.Root, m message) bool {
	if root == nil || !m.BashOK {
		return false
	}

	name, ok := strings.CutPrefix(strings.TrimSpace(m.Command), "cat ")

	name = strings.TrimPrefix(strings.TrimPrefix(name, "-- "), "./")
	if !ok || !fs.ValidPath(name) || strings.HasPrefix(name, "-") || strings.ContainsAny(name, " \t\r\n$`\\\"'<>*?[]{}|&;()~") {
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
		if hidden[i] {
			continue
		}

		if i < imageEnd && m.Role == "user" && len(m.Images) > 0 {
			candidates = append(candidates, checkpointEntry{Index: i})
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

		if m.Role == "user" && len(m.Images) > 0 {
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

type pressure int

const (
	skip pressure = iota
	economic
	force
	emergency
)

func (p ContextPolicy) pressure(used int) pressure {
	if p.Budget == DisabledBudget {
		return skip
	}

	if p.Window > 0 && float64(used) >= 0.95*float64(p.Window) {
		return emergency
	}

	if p.Budget > 0 {
		budget := int(p.Budget)
		if used >= budget {
			return force
		}

		if used >= budget-budget/5 {
			return economic
		}

		return skip
	}

	if p.Window <= 0 {
		return skip
	}

	fraction := float64(used) / float64(p.Window)
	switch {
	case fraction >= 0.85:
		return force
	case fraction >= 0.70:
		return economic
	default:
		return skip
	}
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

	next := *s
	next.Archived = append(slices.Clone(s.Archived), entries...)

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
		s.ContextTokens = max(1, s.contextSize()-saving)
		s.Estimated = true
		a.usageMu.Unlock()
	} else if err := a.commitProjection(&next, -saving); err != nil {
		return 0, err
	}

	return saving, nil
}

func (a *Agent) RestoreContext() error {
	next := *a.session
	next.Archived = nil
	next.ContextPaused = true

	return a.commitProjection(&next, estimateTokens(next.projection())-estimateTokens(a.session.projection()))
}

func (a *Agent) ResumeCompaction() error {
	next := *a.session
	next.ContextPaused = false

	return a.commitProjection(&next, 0)
}

func (a *Agent) commitProjection(next *Session, delta int) error {
	if delta != 0 || len(next.Archived) != len(a.session.Archived) {
		next.ContextTokens = next.contextSize() + delta
		if next.ContextTokens <= 0 {
			next.ContextTokens = estimateTokens(next.projection())
		}

		next.Estimated = true
	}

	if next.Saved() {
		if err := next.save(); err != nil {
			return err
		}
	}

	a.usageMu.Lock()
	a.session.Archived = next.Archived
	a.session.ContextPaused = next.ContextPaused
	a.session.ContextTokens = next.ContextTokens
	a.session.Estimated = next.Estimated
	a.session.Offset = next.Offset
	a.session.stored = next.stored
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
