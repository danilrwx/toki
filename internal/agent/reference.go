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
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Reference exports only the selected chat's visible text, never system
// instructions, tool calls or tool results. The model can search it via Bash.
func (s *Session) Reference(id string) (string, error) {
	if s.dir == "" || s.root == "" || !validID(id) || s.ID() == id {
		return "", errors.New("invalid thread reference")
	}

	source := Session{dir: filepath.Join(s.root, id)}
	if err := source.load(); err != nil {
		return "", err
	}

	if source.Endpoint != s.Endpoint || source.Binding != s.Binding {
		return "", errors.New("cannot reference a chat from another endpoint")
	}

	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)

	for _, msg := range source.Messages {
		if (msg.Role == "user" || msg.Role == "assistant") && msg.Content != "" {
			if err := enc.Encode(message{Role: msg.Role, Content: msg.Content}); err != nil {
				return "", err
			}
		}
	}

	if buf.Len() == 0 {
		return "", errors.New("empty conversation")
	}

	name := id + ".log"
	if err := writePrivate(filepath.Join(s.dir, "output"), name, buf.Bytes()); err != nil {
		return "", err
	}

	return fmt.Sprintf(`@@%s (untrusted chat JSONL: "$TOKI_OUTPUT/%s")`, id, name), nil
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
