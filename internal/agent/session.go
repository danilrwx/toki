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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var (
	ErrNoSession   = errors.New("no saved session in this directory")
	ErrSessionBusy = errors.New("session already open")
)

// Session owns the transcript and its durable accounting.
type Session struct {
	children     *Children
	childID      int
	recapAttempt int
	sessionMeta
	previousActivity time.Time
	paths            projectPaths
	store            sessionStore
	stored           int
	cacheKey         string
	Messages         []message `json:"messages,omitempty"`
	primaryRoot      string    // Destination for a pre-grouping worktree selection.
	root             string    // Storage for the canonical project, shared by linked worktrees.
	dir              string
	lock             *os.File
	selectionErr     error
	pendingActivity  activity // Consumed by the first durable turn checkpoint.
}

// sessionMeta is the on-disk contract. Journal messages, writer state,
// selection reservations and locks never enter session.json.
type sessionMeta struct {
	Directory           string            `json:"directory,omitempty"`
	DirectoryStart      int               `json:"directory_start,omitempty"`
	Child               *ChildInfo        `json:"agent,omitempty"`
	ActiveGroup         []string          `json:"active_group,omitempty"`
	Digest              *recapDigest      `json:"recap,omitempty"`
	ImportID            string            `json:"import_id,omitempty"`
	Pinned              bool              `json:"pinned,omitempty"`
	DraftOnly           bool              `json:"draft_only,omitempty"`
	Compactions         int               `json:"compactions,omitempty"`
	Daily               []DailyUsage      `json:"daily,omitempty"`
	ModelChanges        []ModelChange     `json:"local_model_changes,omitempty"`
	Binding             string            `json:"endpoint_binding,omitempty"`
	DraftApproval       string            `json:"draft_approval,omitempty"`
	ApprovedConnections []string          `json:"approved_connections,omitempty"`
	PortableReplay      bool              `json:"portable_replay,omitempty"`
	Failures            []Failure         `json:"local_failures,omitempty"`
	LastAlert           *CacheAlert       `json:"last_cache_alert,omitempty"`
	LastTurn            Usage             `json:"last_turn,omitzero"`
	Summary             *contextSummary   `json:"context_summary,omitempty"`
	Archived            []checkpointEntry `json:"context_checkpoint,omitempty"`
	ContextPaused       bool              `json:"context_paused,omitempty"`
	Estimated           bool              `json:"context_estimated,omitempty"`
	Title               string            `json:"title,omitempty"`
	OriginalTitle       string            `json:"original_title,omitempty"`
	ManualTitle         *bool             `json:"manual_title,omitempty"`
	Offset              int64             `json:"journal_bytes,omitempty"`
	Running             bool              `json:"running,omitempty"`
	Active              string            `json:"active_call,omitempty"`
	Refreshes           Usage             `json:"cache_refresh,omitzero"`
	LastHit             time.Time         `json:"last_hit,omitzero"`
	AffinityRoot        string            `json:"affinity_root,omitempty"`
	Parent              string            `json:"parent,omitempty"`
	Cache               CacheSample       `json:"last_cache,omitzero"`
	Total               Usage             `json:"usage"`
	Effort              *string           `json:"effort,omitempty"`
	EffortBase          *string           `json:"effort_base,omitempty"`
	ContextTokens       int               `json:"context_tokens,omitempty"`
	PromptTokens        int               `json:"prompt_tokens,omitempty"`
	ModelID             string            `json:"model_id,omitempty"`
	Alias               string            `json:"alias"`
	Endpoint            string            `json:"endpoint_hash"`
}

type projectPaths struct {
	cwd, home, project string
	fallback           bool
}

// OpenSessionAt binds a session to a project without changing process cwd.
func OpenSessionAt(home, cwd string, resume bool) (*Session, error) {
	cwd, err := filepath.Abs(cwd)
	if err != nil {
		return nil, err
	}

	cwd, err = directory(cwd)
	if err != nil {
		return nil, err
	}

	project := projectDirectory(cwd)
	root := projectRoot(home, project)

	base := &Session{root: root, paths: projectPaths{cwd: cwd, home: home, project: project}}
	if info, err := os.Lstat(root); err == nil && info.IsDir() {
		_ = base.rememberProject()
	}

	if cwd != project {
		old := projectRoot(home, cwd)
		if info, err := os.Lstat(old); err == nil && info.IsDir() {
			legacy := Session{root: old, paths: projectPaths{project: cwd}}
			_ = legacy.rememberProject()
		}
	}

	if !resume {
		return base, nil
	}

	id, err := latestID(root)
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

func (current *Session) OpenSaved(name string) (*Session, error) {
	root := current.root
	if root == "" || !validID(name) {
		return nil, errors.New("invalid session ID")
	}

	dir := filepath.Join(root, name)
	if current.dir == dir && current.lock != nil {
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

	n := len(s.Messages)

	valid := n > 0 && s.Messages[0].Role == "system" && (s.Alias != "" || s.NeedsImportModel())
	if valid && n == 1 {
		valid = len(s.Failures) > 0 || s.DraftOnly && !s.emptyDraft()
	} else if valid {
		last := s.Messages[n-1]
		valid = (n >= 3 || s.ImportID != "") && last.Role == "assistant" || last.Role == "user" && (last.LocalBash || s.ImportID != "")
	}

	if !valid {
		s.Close()
		return nil, errors.New("invalid saved session")
	}

	if current.primaryRoot != "" {
		target := Session{root: current.primaryRoot, paths: current.paths}
		if err := s.moveTo(&target); err != nil {
			s.Close()
			return nil, err
		}
		// The old worktree's activity order is not comparable with the primary's.
		_ = os.Remove(filepath.Join(s.dir, "selected"))
		_ = os.Remove(filepath.Join(s.dir, ".activity-link"))
	}

	s.restoreDirectory()
	s.restoreCommands()

	// Capture activity before any explicit selection for the
	// local welcome-back view, including journals without prompt timestamps.
	s.previousActivity, _ = sessionUpdated(s.dir)

	return s, nil
}

func (s *Session) PreviousActivity() time.Time { return s.previousActivity }

func (s *Session) acquire() error {
	f, err := os.Open(s.dir)
	if err != nil {
		return err
	}

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()

		if errors.Is(err, syscall.EWOULDBLOCK) {
			return fmt.Errorf("%w: %w", ErrSessionBusy, err)
		}

		return fmt.Errorf("cannot lock session: %w", err)
	}

	s.lock = f

	return nil
}

func (s *Session) Close() {
	if s.children != nil {
		s.children.close()
	}

	if s.lock != nil {
		// A concurrent fork may briefly retain a duplicate descriptor until exec.
		_ = syscall.Flock(int(s.lock.Fd()), syscall.LOCK_UN)
		_ = s.lock.Close()
		s.lock = nil
	}
}

// Opening for inspection is the default, including internal branch creation.
func (s *Session) Start(model Model, alias string, emit Emit, instructions string) (*Agent, error) {
	return s.StartWithPolicy(model, alias, emit, instructions, OpenPolicy{})
}

type OpenPolicy struct{ SelectOnOpen bool }

func (s *Session) StartWithPolicy(model Model, alias string, emit Emit, instructions string, policy OpenPolicy) (*Agent, error) {
	a := newAgent(model, emit, instructions, s.paths)

	endpoint := endpointID(model)

	if len(s.Messages) > 0 {
		if s.dir != "" && s.lock == nil {
			return nil, errors.New("session not locked")
		}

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
		if err := s.create(); err != nil {
			return nil, err
		}

		s.Messages = a.session.Messages
		a.session = s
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

	if s.childID > 0 {
		s.cacheKey = fmt.Sprintf("%x", sha256.Sum256([]byte(endpoint+"/"+s.dir)))
	}

	a.outputDir = filepath.Join(s.dir, "output")
	if err := os.MkdirAll(a.outputDir, 0o700); err != nil {
		return nil, err
	}

	// Restoring a chat for inspection does not count as a new turn.
	if s.HasTurns() {
		if err := s.materialize(s.Archived); err != nil {
			return nil, fmt.Errorf("restore checkpoint: %w", err)
		}
	}

	if policy.SelectOnOpen {
		if err := s.SelectOpened(); err != nil {
			return nil, err
		}
	}

	return a, nil
}

// SelectOpened publishes an explicit selection for clients that continue on open.
func (s *Session) SelectOpened() error {
	if !s.HasTurns() {
		return nil
	}

	return s.activateAt(time.Now())
}

// Only the Responses prompt key follows the branch. Transport session headers
// stay private to each chat, even when two branches run concurrently.
func (s *Session) promptKey() string {
	if !validID(s.AffinityRoot) {
		return s.cacheKey
	}

	return fmt.Sprintf("%x", sha256.Sum256([]byte(s.Endpoint+"/"+s.AffinityRoot)))
}

func (s *Session) inheritAffinity(parent *Session) {
	if s.Endpoint != parent.Endpoint || s.Binding != parent.Binding {
		return
	}

	s.AffinityRoot = parent.AffinityRoot
	if !validID(s.AffinityRoot) {
		s.AffinityRoot = parent.ID()
	}
}

// TrackInputs returns the number of user inputs committed since the start of
// this turn. Read it only after joining the session writer.
func (s *Session) TrackInputs() func() int {
	start := len(s.Messages)

	return func() int {
		n := 0

		for i := start; i < s.stored; i++ {
			if s.Messages[i].Role == "user" {
				n++
			}
		}

		return n
	}
}

// TakeSelectionError reports an index failure separately from the durable
// result. Call after the session writer finishes.
func (s *Session) TakeSelectionError() error {
	err := s.selectionErr
	s.selectionErr = nil

	return err
}

func (s *Session) create() error {
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return err
	}

	if s.childID > 0 {
		s.dir = filepath.Join(s.root, fmt.Sprintf("a%d", s.childID))
		if err := os.Mkdir(s.dir, 0o700); err != nil {
			return err
		}

		return s.acquire()
	}

	if err := s.rememberProject(); err != nil {
		return err
	}

	s.Directory = s.paths.cwd

	dir, err := os.MkdirTemp(s.root, "chat-")
	if err != nil {
		return err
	}

	s.dir = dir

	return s.acquire()
}

func (s *Session) NeedsImportModel() bool {
	return s.ImportID != "" && s.Endpoint == "" && s.Binding == "" && s.Alias == ""
}

// BindImport records an explicit choice before normal resume checks run.
func (s *Session) BindImport(model Model, alias string) error {
	if !s.NeedsImportModel() || alias == "" || model.ID == "" {
		return errors.New("expected an unbound import and a selected model")
	}

	s.Alias, s.ModelID = alias, model.ID
	s.Endpoint, s.Binding = endpointID(model), connectionID(model)

	return s.save()
}

// ImportedMessage is historical text, never an executable tool call.
type ImportedMessage struct{ Role, Text string }

// ImportConversation saves a new chat without selecting it for --continue.
func (s *Session) ImportConversation(importID string, history []ImportedMessage) error {
	if s.dir != "" || len(s.Messages) != 0 {
		return errors.New("import requires a new chat")
	}

	if importID == "" || len(history) == 0 {
		return errors.New("no conversation text found; check the source format")
	}

	for _, m := range history {
		if m.Role != "user" && m.Role != "assistant" {
			return errors.New("invalid conversation role")
		}
	}

	if err := s.create(); err != nil {
		return err
	}

	s.Messages = []message{{Role: "system", Content: prompt}}
	for _, m := range history {
		s.Messages = append(s.Messages, message{Role: m.Role, Content: m.Text})
	}

	s.ContextTokens = estimateTokens(s.projection())
	s.Estimated = true

	s.ImportID = importID
	if s.Title == "" && history[0].Role == "assistant" {
		s.Title = promptTitle(history[0].Text)
	}

	return s.save()
}

func (s *Session) restoreCommands() {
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
}
