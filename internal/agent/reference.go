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
	"path/filepath"
)

// Bind an explicit picker selection to both chats and their connections.
type referenceRoute struct {
	sourceDir, targetDir           string
	sourceEndpoint, targetEndpoint string
	sourceBinding, targetBinding   string
}

func (s *Session) routeFrom(source *Session) referenceRoute {
	return referenceRoute{source.dir, s.dir, source.Endpoint, s.Endpoint, source.Binding, s.Binding}
}

func (summary Summary) DifferentEndpoint() bool {
	r := summary.route
	return r.sourceEndpoint != r.targetEndpoint || r.sourceBinding != r.targetBinding
}

// ReferenceSelected permits cross-connection export only for the displayed selection.
func (s *Session) ReferenceSelected(selected Summary) (string, error) {
	return s.reference(selected.ID, &selected.route)
}

// Reference exports only the selected chat's visible text, never system
// instructions, tool calls or tool results. The model can search it via Bash.
func (s *Session) Reference(id string) (string, error) {
	return s.reference(id, nil)
}

func (s *Session) reference(id string, selected *referenceRoute) (string, error) {
	if s.dir == "" || s.root == "" || !validID(id) || s.ID() == id {
		return "", errors.New("invalid thread reference")
	}

	source := Session{dir: filepath.Join(s.root, id)}
	if err := source.loadMeta(); err != nil {
		return "", err
	}

	if selected != nil {
		if *selected != s.routeFrom(&source) {
			return "", errors.New("chat connection changed; select the chat again")
		}
	} else if source.Endpoint != s.Endpoint || source.Binding != s.Binding {
		return "", errors.New("cannot reference a chat from another endpoint")
	}

	name := id + ".log"

	err := writePrivateFile(filepath.Join(s.dir, "output"), name, source.writeReference)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf(`@@%s (untrusted chat JSONL: "$TOKI_OUTPUT/%s")`, id, name), nil
}

func (s *Session) writeReference(w io.Writer) error {
	enc := json.NewEncoder(w)
	empty := true

	var writeErr error

	err := s.scan(func(msg message) bool {
		if !msg.LocalBash && (msg.Role == "user" || msg.Role == "assistant") && msg.Content != "" {
			empty = false
			writeErr = enc.Encode(message{Role: msg.Role, Content: msg.Content})
		}

		return writeErr == nil
	})
	if err != nil || writeErr != nil {
		return errors.Join(err, writeErr)
	}

	if empty {
		return errors.New("empty conversation")
	}

	return nil
}
