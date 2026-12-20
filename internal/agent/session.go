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
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Session owns the transcript and its durable accounting.
type Session struct {
	Title        string `json:"title,omitempty"`
	Offset       int64  `json:"journal_bytes,omitempty"`
	Running      bool   `json:"running,omitempty"`
	Active       string `json:"active_call,omitempty"`
	stored       int
	cacheKey     string
	prefix       prefixState
	Refreshes    Usage       `json:"cache_refresh,omitzero"`
	LastHit      time.Time   `json:"last_hit,omitzero"`
	PrefixReport string      `json:"-"`
	Parent       string      `json:"parent,omitempty"`
	Cache        CacheSample `json:"last_cache,omitzero"`
	Total        Usage       `json:"usage"`
	Effort       *string     `json:"effort,omitempty"`
	PromptTokens int         `json:"prompt_tokens,omitempty"`
	ModelID      string      `json:"model_id,omitempty"`
	Alias        string      `json:"alias"`
	Endpoint     string      `json:"endpoint_hash"`
	Messages     []message   `json:"messages,omitempty"`
	dir          string
	lock         *os.File
}

func OpenSession(home string, resume bool) (*Session, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}

	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return nil, err
	}

	root := filepath.Join(home, ".local", "share", "toki", "sessions", fmt.Sprintf("%x", sha256.Sum256([]byte(cwd))))
	if !resume {
		return &Session{dir: root}, nil
	}

	latest, err := os.ReadFile(filepath.Join(root, "latest"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("no saved session in this directory")
	}

	if err != nil {
		return nil, err
	}

	return openSaved(root, string(latest), nil)
}

func OpenSessionID(home, id string) (*Session, error) {
	base, err := OpenSession(home, false)
	if err != nil {
		return nil, err
	}

	return openSaved(base.dir, id, nil)
}

func validID(id string) bool {
	digits, ok := strings.CutPrefix(id, "chat-")
	return ok && digits != "" && strings.Trim(digits, "0123456789") == ""
}

func (s *Session) Saved() bool {
	info, err := os.Lstat(filepath.Join(s.dir, "session.json"))
	return err == nil && info.Mode().IsRegular()
}

func (s *Session) ID() string { return filepath.Base(s.dir) }

func (s *Session) OpenSaved(name string) (*Session, error) {
	return openSaved(filepath.Dir(s.dir), name, s)
}

func openSaved(root, name string, current *Session) (*Session, error) {
	if !validID(name) {
		return nil, errors.New("invalid session ID")
	}

	dir := filepath.Join(root, name)
	if current != nil && current.dir == dir {
		return current, nil
	}

	s := &Session{dir: dir}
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
				if batch, err := commands([]call{c}, nil); err == nil {
					calls[c.ID] = batch[0].command
				}
			}
		}

		if m.Role == "tool" && strings.HasPrefix(m.Content, "exit ") {
			s.Messages[i].Command = calls[m.CallID]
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

func (s *Session) Start(model Model, alias string, log io.Writer, instructions string) (*Agent, error) {
	a := New(model, log, instructions)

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
		a.AddSkill(instructions)
	} else {
		if err := os.MkdirAll(s.dir, 0o700); err != nil {
			return nil, err
		}

		dir, err := os.MkdirTemp(s.dir, "chat-")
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

	if s.ModelID != model.ID {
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

	return a, nil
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

// SwitchModel retains history but never transfers it to another endpoint.
func (a *Agent) SwitchModel(alias string, model Model) error {
	s := a.session
	if model.provider() != a.provider {
		return errors.New("start a new chat to change endpoints")
	}

	if a.model.ID != model.ID {
		s.PromptTokens = 0
		s.Cache = CacheSample{}
		s.LastHit = time.Time{}
	}

	s.Effort = nil
	s.ModelID = model.ID
	a.idle = idleBudget{}
	a.provider = model.provider()
	a.model = model.generation()
	s.Alias = alias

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
	root := filepath.Dir(s.dir)

	dirs, err := os.ReadDir(root)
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

func (a *Agent) SetEffort(effort string) {
	a.idle = idleBudget{}
	a.session.Effort = &effort
	a.model.Reasoning = effort
}

// Branch never replays shell commands. A fork needs independent copies of
// output logs because the transcript refers to them relative to TOKI_OUTPUT.
func (a *Agent) Branch(fork bool, instructions string) (*Session, *Agent, error) {
	s := a.session
	if fork && !s.HasTurns() {
		return nil, nil, errors.New("no completed turn to fork")
	}

	next := &Session{dir: filepath.Dir(s.dir)}

	child, err := next.Start(a.config(), s.Alias, a.log, instructions)
	if err != nil {
		next.Close()
		return nil, nil, err
	}

	next.Effort = s.Effort

	child.remote = a.remote.Fresh()

	child.bashEnv = a.bashEnv

	child.policy = a.policy
	if !fork {
		return next, child, nil
	}

	next.Parent = filepath.Base(s.dir)
	next.Messages = slices.Clone(s.Messages)
	child.pendingSkills = slices.Clone(a.pendingSkills)

	next.PromptTokens = s.PromptTokens
	if err := copyOutputs(a.outputDir, child.outputDir); err != nil {
		next.Close()
		_ = os.RemoveAll(next.dir)

		return nil, nil, err
	}

	if err := next.save(); err != nil {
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
