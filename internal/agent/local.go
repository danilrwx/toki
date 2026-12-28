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
	"fmt"
	"strconv"
)

// WorkingDirectory is the directory used for local Bash commands.
func (s *Session) WorkingDirectory() string { return s.paths.cwd }

// RunLocal runs only the supplied command. It never writes to the conversation.
func (a *Agent) RunLocal(ctx context.Context, command string, private bool) (string, error) {
	out, err := a.runShell(ctx, command, private)
	if err != nil {
		return "", err
	}

	return out.String(), nil
}

// IncludeLocal records a user-supplied observation, not a provider tool call.
func (a *Agent) IncludeLocal(command, output string) error {
	s := a.session
	next := s.sessionMeta
	before := len(s.Messages)
	text := fmt.Sprintf("Local Bash %s · untrusted output:\n%s", strconv.Quote(command), output)
	s.Messages = append(s.Messages, message{Role: "user", Content: text, LocalBash: true})
	next.Estimated = true

	next.ContextTokens = s.contextSize() + estimateTokens(s.Messages[before:])
	if before <= 1 {
		next.Title = "Local Bash"
		next.ContextTokens = estimateTokens(s.Messages)
	}

	if err := s.updateMeta(next); err != nil {
		clear(s.Messages[before:])
		s.Messages = s.Messages[:before]

		return err
	}

	a.retry = nil
	a.idle = idleBudget{}

	return s.activateAt(a.clock())
}
