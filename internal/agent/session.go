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
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Session owns the transcript and its durable accounting.
type Session struct {
	Daily               []DailyUsage      `json:"daily,omitempty"`
	ModelChanges        []ModelChange     `json:"local_model_changes,omitempty"`
	Binding             string            `json:"endpoint_binding,omitempty"`
	ApprovedConnections []string          `json:"approved_connections,omitempty"`
	PortableReplay      bool              `json:"portable_replay,omitempty"`
	Failures            []Failure         `json:"local_failures,omitempty"`
	LastAlert           *CacheAlert       `json:"last_cache_alert,omitempty"`
	LastTurn            Usage             `json:"last_turn,omitzero"`
	Archived            []checkpointEntry `json:"context_checkpoint,omitempty"`
	ContextPaused       bool              `json:"context_paused,omitempty"`
	Estimated           bool              `json:"context_estimated,omitempty"`
	paths               projectPaths
	store               sessionStore
	Title               string `json:"title,omitempty"`
	Offset              int64  `json:"journal_bytes,omitempty"`
	Running             bool   `json:"running,omitempty"`
	Active              string `json:"active_call,omitempty"`
	stored              int
	cacheKey            string
	Refreshes           Usage       `json:"cache_refresh,omitzero"`
	LastHit             time.Time   `json:"last_hit,omitzero"`
	Parent              string      `json:"parent,omitempty"`
	Cache               CacheSample `json:"last_cache,omitzero"`
	Total               Usage       `json:"usage"`
	Effort              *string     `json:"effort,omitempty"`
	EffortBase          *string     `json:"effort_base,omitempty"`
	ContextTokens       int         `json:"context_tokens,omitempty"`
	PromptTokens        int         `json:"prompt_tokens,omitempty"`
	ModelID             string      `json:"model_id,omitempty"`
	Alias               string      `json:"alias"`
	Endpoint            string      `json:"endpoint_hash"`
	Messages            []message   `json:"messages,omitempty"`
	root                string      // Fixed to the canonical working directory at OpenSession.
	dir                 string
	lock                *os.File
}

type projectPaths struct{ cwd, home string }

func OpenSession(home string, resume bool) (*Session, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}

	return OpenSessionAt(home, cwd, resume)
}

// OpenSessionAt binds a session to a project without changing process cwd.
func OpenSessionAt(home, cwd string, resume bool) (*Session, error) {
	cwd, err := filepath.Abs(cwd)
	if err != nil {
		return nil, err
	}

	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return nil, err
	}

	root := filepath.Join(home, ".local", "share", "toki", "sessions", fmt.Sprintf("%x", sha256.Sum256([]byte(cwd))))

	base := &Session{root: root, paths: projectPaths{cwd: cwd, home: home}}
	if !resume {
		return base, nil
	}

	id, err := latestID(root)
	if err != nil {
		return nil, err
	}

	return base.OpenSaved(id)
}

func OpenSessionID(home, id string) (*Session, error) {
	base, err := OpenSession(home, false)
	if err != nil {
		return nil, err
	}

	return base.OpenSaved(id)
}

func validID(id string) bool {
	digits, ok := strings.CutPrefix(id, "chat-")
	return ok && digits != "" && strings.Trim(digits, "0123456789") == ""
}

func (s *Session) Saved() bool {
	if s.dir == "" {
		return false
	}

	info, err := os.Lstat(filepath.Join(s.dir, "session.json"))

	return err == nil && info.Mode().IsRegular()
}

func (s *Session) ID() string { return filepath.Base(s.dir) }

// NewChat keeps the same project even if the caller changed cwd or HOME.
func (s *Session) NewChat() (*Session, error) {
	if s.root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}

		return OpenSession(home, false)
	}

	return &Session{root: s.root, store: s.store, paths: s.paths}, nil
}

func (current *Session) OpenSaved(name string) (*Session, error) {
	root := current.root
	if root == "" || !validID(name) {
		return nil, errors.New("invalid session ID")
	}

	dir := filepath.Join(root, name)
	if current.dir == dir {
		return current, nil
	}

	s := &Session{root: root, dir: dir, store: current.store, paths: current.paths}
	if err := s.acquire(); err != nil {
		return nil, err
	}

	err := s.load()
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("read session: %w", err)
	}

	onlyErrors := len(s.Messages) == 1 && len(s.Failures) > 0
	if len(s.Messages) == 0 || s.Messages[0].Role != "system" || s.Alias == "" || !onlyErrors && (len(s.Messages) < 3 || s.Messages[len(s.Messages)-1].Role != "assistant") {
		s.Close()
		return nil, errors.New("invalid saved session")
	}

	// Only label commands with recorded results. Call IDs may repeat across turns.
	calls := make(map[string]string)

	for i, m := range s.Messages {
		if m.Role == "assistant" {
			clear(calls)

			for _, c := range m.Calls {
				if c.Function.Name != "bash" {
					continue
				}

				if command, err := parseBash(c.Function.Arguments); err == nil {
					calls[c.ID] = command
				}
			}
		}

		if m.Role == "tool" && calls[m.CallID] != "" && strings.HasPrefix(m.Content, "exit ") {
			s.Messages[i].Command = calls[m.CallID]
			// Journals before bash_ok encoded the outcome only in the preview.
			if !m.BashOK {
				s.Messages[i].BashOK = strings.HasPrefix(m.Content, "exit 0\n")
			}
		}
	}

	return s, nil
}

func (s *Session) acquire() error {
	f, err := os.Open(s.dir)
	if err != nil {
		return err
	}

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return fmt.Errorf("cannot lock session (already open?): %w", err)
	}

	s.lock = f

	return nil
}

func (s *Session) Close() {
	if s.lock != nil {
		// A concurrent fork may briefly retain a duplicate descriptor until exec.
		_ = syscall.Flock(int(s.lock.Fd()), syscall.LOCK_UN)
		_ = s.lock.Close()
		s.lock = nil
	}
}

func (s *Session) Start(model Model, alias string, emit Emit, instructions string) (*Agent, error) {
	a := newAgent(model, emit, instructions, s.paths)

	endpoint := endpointID(model)
	if len(s.Messages) > 0 {
		if s.Endpoint != endpoint || s.Binding != "" && s.Binding != connectionID(model) {
			return nil, errors.New("refusing to send saved history to a different endpoint")
		}

		if model.Provider != "" && alias == s.Alias && s.ModelID != "" && s.ModelID != model.ID {
			return nil, errors.New("saved model alias now points to a different model; specify --model provider/model explicitly")
		}

		a.session = s
		a.usage = s.LastTurn
		a.AddSkill(instructions)
	} else {
		if err := os.MkdirAll(s.root, 0o700); err != nil {
			return nil, err
		}

		dir, err := os.MkdirTemp(s.root, "chat-")
		if err != nil {
			return nil, err
		}

		s.dir = dir
		s.Messages = a.session.Messages

		a.session = s
		if err := s.acquire(); err != nil {
			return nil, err
		}
	}

	if s.HasTurns() && s.contextSize() == 0 {
		s.ContextTokens = estimateTokens(s.projection())
	}

	if s.ModelID != model.ID {
		if s.ModelID != "" {
			s.PortableReplay = true
		}

		s.ContextTokens = s.contextSize()
		s.PromptTokens = 0
		s.Cache = CacheSample{}
		s.LastHit = time.Time{}
	}

	// Old metadata has no baseline. Trust it only when no effort is configured.
	base := ""
	if s.EffortBase != nil {
		base = *s.EffortBase
	}

	if s.ModelID != model.ID || s.Alias != alias || base != model.Reasoning {
		s.Effort, s.EffortBase = nil, nil
	} else if s.Effort != nil {
		a.model.Reasoning = *s.Effort
	}

	s.ModelID = model.ID
	s.Alias, s.Endpoint = alias, endpoint
	s.Binding = connectionID(model)
	// Keep routing stable across tool calls and resume, without exposing local paths.
	s.cacheKey = fmt.Sprintf("%x", sha256.Sum256([]byte(endpoint+"/"+s.ID())))

	a.outputDir = filepath.Join(s.dir, "output")
	if err := os.MkdirAll(a.outputDir, 0o700); err != nil {
		return nil, err
	}

	// Selecting an existing chat is enough to resume it next time. A new
	// draft must not displace the last saved chat until its first checkpoint.
	if s.HasTurns() {
		if err := s.materialize(s.Archived); err != nil {
			return nil, fmt.Errorf("restore checkpoint: %w", err)
		}

		if err := s.activate(); err != nil {
			return nil, err
		}
	}

	return a, nil
}

func (s *Session) MessageCount() int { return len(s.Messages) }

// Inputs and transcript entries expose no mutable journal or wire data.
func (s *Session) Input(index int) (Input, bool) {
	if index < 0 || index >= len(s.Messages) || s.Messages[index].Role != "user" {
		return Input{}, false
	}

	m := s.Messages[index]

	return Input{Text: m.Content, Images: slices.Clone(m.Images)}, true
}

type EntryKind uint8

const (
	UserEntry EntryKind = iota
	AnswerEntry
	CommandEntry
	FailureEntry
	ModelEntry
)

type Entry struct {
	Reply   *ReplyStats
	RanTool bool
	Kind    EntryKind
	Text    string
	Images  []string
}

// Failure is local display metadata anchored after a journal entry. Neither
// the diagnostic nor the execution warning is part of the model projection.
type Failure struct {
	Order       int    `json:"order,omitempty"`
	After       int    `json:"after"`
	Text        string `json:"text"`
	RanTool     bool   `json:"ran_tool,omitempty"`
	Interrupted bool   `json:"interrupted,omitempty"`
}

type ModelChange struct {
	Order int    `json:"order,omitempty"`
	After int    `json:"after"`
	Alias string `json:"alias"`
}

func (s *Session) HasTranscript() bool { return s.HasTurns() || len(s.Failures) > 0 }

func (m message) entry() (Entry, bool) {
	switch {
	case m.Role == "user":
		return Entry{Kind: UserEntry, Text: m.Content, Images: slices.Clone(m.Images)}, true
	case m.Role == "assistant" && m.Content != "":
		e := Entry{Kind: AnswerEntry, Text: m.Content}
		if m.Reply != nil {
			value := *m.Reply
			e.Reply = &value
		}

		return e, true
	case m.Role == "tool" && m.Command != "":
		return Entry{Kind: CommandEntry, Text: m.Command}, true
	default:
		return Entry{}, false
	}
}

// Merge display events sharing the same journal position in recorded order.
// Entries from old versions have Order == 0 and retain their legacy ordering.
func (s *Session) Transcript(yield func(Entry) bool) {
	pending, changes := s.Failures, s.ModelChanges
	for index, m := range s.Messages {
		after := index + 1
		interrupted := false

		for _, f := range pending {
			if f.After > after {
				break
			}

			if f.After == after && f.Interrupted {
				interrupted = true
				break
			}
		}

		if e, ok := m.entry(); ok && !interrupted && !yield(e) {
			return
		}

		for {
			hasFailure := len(pending) > 0 && pending[0].After <= after

			hasChange := len(changes) > 0 && changes[0].After <= after
			if !hasFailure && !hasChange {
				break
			}

			if hasFailure && (!hasChange || pending[0].After < changes[0].After || pending[0].After == changes[0].After && pending[0].Order <= changes[0].Order) {
				f := pending[0]
				pending = pending[1:]

				if !yield(Entry{Kind: FailureEntry, Text: f.Text, RanTool: f.RanTool}) {
					return
				}
			} else {
				change := changes[0]
				changes = changes[1:]

				if !yield(Entry{Kind: ModelEntry, Text: change.Alias}) {
					return
				}
			}
		}
	}
}

func (s *Session) eventOrder() int {
	n := 0
	if len(s.Failures) > 0 {
		n = s.Failures[len(s.Failures)-1].Order
	}

	if len(s.ModelChanges) > 0 {
		n = max(n, s.ModelChanges[len(s.ModelChanges)-1].Order)
	}

	return n + 1
}

func (s *Session) appendFailure(f Failure) {
	f.After = len(s.Messages)
	f.Order = s.eventOrder()
	s.Failures = append(s.Failures, f)
}

// LastAnswer omits synthetic interruption markers and tool-only messages.
func (s *Session) LastAnswer() string {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		m := s.Messages[i]
		if m.Role == "assistant" && strings.TrimSpace(m.Content) != "" && m.Content != interruptedReply {
			return m.Content
		}
	}

	return ""
}

func (s *Session) noteFailure(scope string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}

	s.appendFailure(Failure{Text: scope + safeFailure(err)})
}

func (s *Session) LastReplyStats() (ReplyStats, bool) {
	if len(s.Messages) > 0 {
		if reply := s.Messages[len(s.Messages)-1].Reply; reply != nil {
			return *reply, true
		}
	}

	return ReplyStats{}, false
}

func (s *Session) Last() (string, string) {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		if s.Messages[i].Role == "user" {
			return s.Messages[i].Content, s.Messages[len(s.Messages)-1].Content
		}
	}

	return "", ""
}

func writePrivate(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, ".session-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()

	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}

	return os.Rename(f.Name(), filepath.Join(dir, name))
}

func endpointID(model Model) string {
	scope := model.URL
	if model.Provider != "" {
		protocol := "openai-chat-completions"
		if model.Responses {
			protocol = "openai-responses"
		} else if model.Anthropic {
			protocol = "anthropic-messages"
		}

		if model.ChatGPT {
			protocol += "/chatgpt"
		}

		scope = strings.Join([]string{model.Provider, protocol, model.KeyEnv, model.URL}, "\x00")
	}

	return fmt.Sprintf("%x", sha256.Sum256([]byte(scope)))
}

// Include the authentication mode and exact URL in the approval, even when
// compatibility requires retaining an older on-disk endpoint hash.
func connectionID(m Model) string { return fmt.Sprintf("%x", digest(m.provider())) }

func (a *Agent) ConnectionApproved(m Model) bool {
	return a.SameConnection(m) || slices.Contains(a.session.ApprovedConnections, connectionID(m))
}

func (a *Agent) NeedsConnectionApproval(m Model) bool {
	return !a.ConnectionApproved(m) && (a.session.HasTurns() || len(a.pendingSkills) > 0 || len(a.session.Messages) > 0 && a.session.Messages[0].Content != prompt)
}

// SameConnection includes the protocol and credential source, not just the URL.
func (a *Agent) SameConnection(model Model) bool { return model.provider() == a.provider }

// SwitchModel retains history and refuses an unapproved connection.
func (a *Agent) SwitchModel(alias string, model Model) error {
	return a.switchModel(alias, model, false)
}

// ApproveConnection is used only after the user explicitly accepts sharing history.
func (a *Agent) ApproveConnection(alias string, model Model) error {
	return a.switchModel(alias, model, true)
}

func (a *Agent) switchModel(alias string, model Model, approved bool) error {
	changed := !a.SameConnection(model)
	if a.NeedsConnectionApproval(model) && !approved {
		return errors.New("confirm before sending history to another connection")
	}

	s := a.session
	if !changed && s.Alias == alias && s.ModelID == model.ID {
		return nil
	}

	next := *s
	if changed || a.model.ID != model.ID {
		next.PortableReplay = true
		next.Estimated = true
		next.ContextTokens = s.contextSize()
		next.PromptTokens = 0
		next.Cache = CacheSample{}
		next.LastHit = time.Time{}
	}

	next.Effort, next.EffortBase = nil, nil
	next.ModelID = model.ID

	next.Alias = alias
	if s.HasTranscript() {
		next.ModelChanges = append(slices.Clone(s.ModelChanges), ModelChange{After: len(s.Messages), Alias: alias, Order: s.eventOrder()})
	}

	if changed {
		next.Endpoint = endpointID(model)
		next.Binding = connectionID(model)
		next.cacheKey = fmt.Sprintf("%x", sha256.Sum256([]byte(next.Endpoint+"/"+next.ID())))
		next.ApprovedConnections = slices.Clone(s.ApprovedConnections)

		if a.provider.URL != "" {
			old := connectionID(a.config())
			if !slices.Contains(next.ApprovedConnections, old) {
				next.ApprovedConnections = append(next.ApprovedConnections, old)
			}
		}

		id := connectionID(model)
		if !slices.Contains(next.ApprovedConnections, id) {
			next.ApprovedConnections = append(next.ApprovedConnections, id)
		}
	}
	// An existing session must remember the choice even if the user exits
	// before sending another prompt. Never publish an empty chat or edit draft.
	if s.stored > 0 || s.Saved() {
		if err := next.save(); err != nil {
			return fmt.Errorf("save model selection: %w", err)
		}
	}

	*s = next
	a.idle = idleBudget{}

	a.model = model.generation()
	a.defaultEffort = model.Reasoning

	if changed {
		a.provider = model.provider()
		a.backend = newHTTPModel(a.provider, s.paths.home)
		a.ClearLimits()
	}

	return nil
}

type Summary struct {
	ID, Alias, Title, Parent string
	Updated                  time.Time
	Current                  bool
	dir                      string
}

// Prompts is lazy: Ctrl+R stops after collecting enough recent inputs.
func (summary Summary) Prompts() []string {
	saved := Session{dir: summary.dir}
	if saved.loadMeta() != nil {
		return nil
	}

	var prompts []string

	err := saved.scan(func(m message) bool {
		if m.Role == "user" {
			prompts = append(prompts, m.Content)
		}

		return true
	})
	if err != nil {
		return nil
	}

	return prompts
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
		if saved.loadMeta() != nil || saved.Alias == "" {
			continue
		}

		if saved.Title == "" && saved.readTitle() != nil {
			continue
		}

		if saved.Title != "" {
			list = append(list, Summary{ID: dir.Name(), Title: saved.Title, Parent: saved.Parent, Alias: saved.Alias, Updated: updated, Current: dir.Name() == s.ID(), dir: saved.dir})
		}
	}

	slices.SortStableFunc(list, func(a, b Summary) int { return b.Updated.Compare(a.Updated) })

	return list, nil
}

func (a *Agent) SetEffort(effort string) error {
	return a.setEffort(&effort, a.defaultEffort)
}

// SetDefaultEffort applies the configured effort and removes the chat override.
func (a *Agent) SetDefaultEffort(effort string) error {
	return a.setEffort(nil, effort)
}

func (a *Agent) setEffort(override *string, base string) error {
	next := *a.session
	next.Effort, next.EffortBase = override, nil
	effort := base

	if override != nil {
		next.EffortBase = &base
		effort = *override
	}

	if next.stored > 0 || next.Saved() {
		if err := next.save(); err != nil {
			return fmt.Errorf("save reasoning effort: %w", err)
		}
	}

	*a.session = next
	a.idle = idleBudget{}
	a.model.Reasoning = effort
	a.defaultEffort = base

	return nil
}

// Branch never replays shell commands. A fork needs independent copies of
// output logs because the transcript refers to them relative to TOKI_OUTPUT.
func (a *Agent) Branch(fork bool, instructions string) (*Session, *Agent, error) {
	return a.branch(fork, fork, instructions)
}

func (a *Agent) branch(fork, inheritEffort bool, instructions string) (*Session, *Agent, error) {
	s := a.session
	if fork && !s.HasTurns() {
		return nil, nil, errors.New("no completed turn to fork")
	}

	next := &Session{root: s.root, store: s.store, paths: s.paths}

	model := a.config()
	model.Reasoning = a.defaultEffort

	child, err := next.Start(model, s.Alias, a.emit, instructions)
	if err != nil {
		next.Close()
		return nil, nil, err
	}

	if inheritEffort {
		next.Effort, next.EffortBase = s.Effort, s.EffortBase
		child.model.Reasoning = a.model.Reasoning
	}

	child.backend = a.backend
	child.shell = a.shell
	child.now = a.now
	child.newTools = a.newTools
	child.remote = a.newTools()

	child.bashEnv = a.bashEnv

	child.policy = a.policy

	child.contextPolicy = a.contextPolicy
	if !fork {
		return next, child, nil
	}

	next.Parent = filepath.Base(s.dir)
	next.Messages = slices.Clone(s.Messages)
	next.inheritCheckpoint(s)
	next.Estimated = s.Estimated
	child.pendingSkills = slices.Clone(a.pendingSkills)

	next.PromptTokens = s.PromptTokens

	next.ContextTokens = s.contextSize()
	if err := copyOutputs(a.outputDir, child.outputDir); err != nil {
		next.Close()
		_ = os.RemoveAll(next.dir)

		return nil, nil, err
	}

	if err := next.saveTurn(); err != nil {
		next.Close()
		return nil, nil, err
	}

	return next, child, nil
}

func copyOutputs(src, dst string) error {
	files, err := os.ReadDir(src)
	if err != nil {
		return err
	}

	for _, file := range files {
		name := file.Name()
		if !strings.HasSuffix(name, ".log") {
			continue
		}

		if !file.Type().IsRegular() {
			return fmt.Errorf("invalid output file %q", name)
		}

		data, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			return err
		}

		if err := writePrivate(dst, name, data); err != nil {
			return err
		}
	}

	return nil
}

// HandoffBranch records ancestry only after the user has a usable brief.
func (a *Agent) HandoffBranch(instructions string) (*Session, *Agent, error) {
	s, child, err := a.Branch(false, instructions)
	if err == nil {
		s.Parent = a.session.ID()
	}

	return s, child, err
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
