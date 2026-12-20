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
	"slices"
	"strings"
	"syscall"
	"time"
)

// Session owns the transcript and its durable accounting.
type Session struct {
	LastTurn      Usage             `json:"last_turn,omitzero"`
	Archived      []checkpointEntry `json:"context_checkpoint,omitempty"`
	ContextPaused bool              `json:"context_paused,omitempty"`
	Estimated     bool              `json:"context_estimated,omitempty"`
	paths         projectPaths
	store         sessionStore
	Title         string `json:"title,omitempty"`
	Offset        int64  `json:"journal_bytes,omitempty"`
	Running       bool   `json:"running,omitempty"`
	Active        string `json:"active_call,omitempty"`
	stored        int
	cacheKey      string
	Refreshes     Usage       `json:"cache_refresh,omitzero"`
	LastHit       time.Time   `json:"last_hit,omitzero"`
	Parent        string      `json:"parent,omitempty"`
	Cache         CacheSample `json:"last_cache,omitzero"`
	Total         Usage       `json:"usage"`
	Effort        *string     `json:"effort,omitempty"`
	ContextTokens int         `json:"context_tokens,omitempty"`
	PromptTokens  int         `json:"prompt_tokens,omitempty"`
	ModelID       string      `json:"model_id,omitempty"`
	Alias         string      `json:"alias"`
	Endpoint      string      `json:"endpoint_hash"`
	Messages      []message   `json:"messages,omitempty"`
	root          string      // Fixed to the canonical working directory at OpenSession.
	dir           string
	lock          *os.File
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

	if len(s.Messages) < 3 || s.Messages[0].Role != "system" || s.Messages[len(s.Messages)-1].Role != "assistant" || s.Alias == "" {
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
		_ = s.lock.Close()
		s.lock = nil
	}
}

func (s *Session) Start(model Model, alias string, emit Emit, instructions string) (*Agent, error) {
	a := newAgent(model, emit, instructions, s.paths)

	scope := model.URL
	if model.Provider != "" {
		protocol := "openai-chat-completions"
		if model.Responses {
			protocol = "openai-responses"
		}

		if model.ChatGPT {
			protocol += "/chatgpt"
		}

		scope = strings.Join([]string{model.Provider, protocol, model.KeyEnv, model.URL}, "\x00")
	}

	endpoint := fmt.Sprintf("%x", sha256.Sum256([]byte(scope)))
	if len(s.Messages) > 0 {
		if s.Endpoint != endpoint {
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
		s.ContextTokens = s.contextSize()
		s.PromptTokens = 0
		s.Cache = CacheSample{}
		s.LastHit = time.Time{}
		s.Effort = nil
	} else if s.Effort != nil {
		a.model.Reasoning = *s.Effort
	}

	s.ModelID = model.ID
	s.Alias, s.Endpoint = alias, endpoint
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
)

type Entry struct {
	Kind   EntryKind
	Text   string
	Images []string
}

func (s *Session) Transcript(yield func(Entry) bool) {
	for _, m := range s.Messages {
		var e Entry

		switch {
		case m.Role == "user":
			e = Entry{UserEntry, m.Content, slices.Clone(m.Images)}
		case m.Role == "assistant" && m.Content != "":
			e = Entry{Kind: AnswerEntry, Text: m.Content}
		case m.Role == "tool" && m.Command != "":
			e = Entry{Kind: CommandEntry, Text: m.Command}
		default:
			continue
		}

		if !yield(e) {
			return
		}
	}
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

// SameConnection includes the protocol and credential source, not just the URL.
func (a *Agent) SameConnection(model Model) bool { return model.provider() == a.provider }

// SwitchModel retains history but never transfers it to another endpoint.
func (a *Agent) SwitchModel(alias string, model Model) error {
	if !a.SameConnection(model) {
		return errors.New("start a new chat to change endpoints")
	}

	s := a.session
	if s.Alias == alias && s.ModelID == model.ID {
		return nil
	}

	next := *s
	if a.model.ID != model.ID {
		next.ContextTokens = s.contextSize()
		next.PromptTokens = 0
		next.Cache = CacheSample{}
		next.LastHit = time.Time{}
	}

	next.Effort = nil
	next.ModelID = model.ID
	next.Alias = alias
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

		path := filepath.Join(root, dir.Name(), "session.json")

		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}

		if selected, err := os.Lstat(filepath.Join(filepath.Dir(path), "selected")); err == nil && selected.Mode().IsRegular() {
			info = selected
		}

		saved := Session{dir: filepath.Dir(path)}
		if saved.loadMeta() != nil || saved.Alias == "" {
			continue
		}

		if saved.Title == "" && saved.readTitle() != nil {
			continue
		}

		if saved.Title != "" {
			list = append(list, Summary{ID: dir.Name(), Title: saved.Title, Parent: saved.Parent, Alias: saved.Alias, Updated: info.ModTime(), Current: dir.Name() == s.ID(), dir: saved.dir})
		}
	}

	slices.SortStableFunc(list, func(a, b Summary) int { return b.Updated.Compare(a.Updated) })

	return list, nil
}

func (a *Agent) SetEffort(effort string) error {
	next := *a.session

	next.Effort = &effort
	if next.stored > 0 || next.Saved() {
		if err := next.save(); err != nil {
			return fmt.Errorf("save reasoning effort: %w", err)
		}
	}

	*a.session = next
	a.idle = idleBudget{}
	a.model.Reasoning = effort

	return nil
}

// Branch never replays shell commands. A fork needs independent copies of
// output logs because the transcript refers to them relative to TOKI_OUTPUT.
func (a *Agent) Branch(fork bool, instructions string) (*Session, *Agent, error) {
	s := a.session
	if fork && !s.HasTurns() {
		return nil, nil, errors.New("no completed turn to fork")
	}

	next := &Session{root: s.root, store: s.store, paths: s.paths}

	child, err := next.Start(a.config(), s.Alias, a.emit, instructions)
	if err != nil {
		next.Close()
		return nil, nil, err
	}

	next.Effort = s.Effort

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
