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
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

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
		child.instructions = a.instructions
	}

	child.backend = a.backend
	child.shell = a.shell
	child.now = a.now
	child.newTools = a.newTools
	child.remote = a.newTools()

	child.loadSkills = a.loadSkills
	child.bashEnv = a.bashEnv

	child.policy = a.policy

	child.contextPolicy = a.contextPolicy
	if !fork {
		return next, child, nil
	}

	next.inheritAffinity(s)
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

func copyOutputs(src, dst string) error { return copyOutputsContext(context.Background(), src, dst) }

func copyOutputsContext(ctx context.Context, src, dst string) error {
	files, err := os.ReadDir(src)
	if err != nil {
		return err
	}

	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}

		name := file.Name()
		if !strings.HasSuffix(name, ".log") {
			continue
		}

		if !file.Type().IsRegular() {
			return fmt.Errorf("invalid output file %q", name)
		}

		if err := writePrivateFile(dst, name, func(w io.Writer) error {
			f, err := os.Open(filepath.Join(src, name))
			if err != nil {
				return err
			}
			defer func() { _ = f.Close() }()

			_, err = io.Copy(w, f)

			return err
		}); err != nil {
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

// EditBranch forks immediately before a user message. The prefix alone may
// not end with an answer; do not make it resumable until the new turn succeeds.
func (a *Agent) EditBranch(index int) (*Session, *Agent, error) {
	s := a.session
	if index < 1 || index >= len(s.Messages) || s.Messages[index].Role != "user" {
		return nil, nil, errors.New("select a user message")
	}

	next, child, err := a.branch(false, true, "")
	if err != nil {
		return nil, nil, err
	}

	next.inheritAffinity(s)
	next.Parent = s.ID()

	next.Messages = slices.Clone(s.Messages[:index])

	next.inheritCheckpoint(s)

	next.ContextTokens = estimateTokens(next.projection())
	if err := copyOutputs(a.outputDir, child.outputDir); err != nil {
		next.Close()
		_ = os.RemoveAll(next.dir)

		return nil, nil, err
	}

	return next, child, nil
}
