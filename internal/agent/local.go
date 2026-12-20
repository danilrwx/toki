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

// RunLocal runs only the supplied command. It never writes to the conversation.
func (a *Agent) RunLocal(ctx context.Context, command string) (string, error) {
	out, err := a.runShell(ctx, command)
	if err != nil {
		return "", err
	}

	return out.String(), nil
}

// IncludeLocal records a user-supplied observation, not a provider tool call.
func (a *Agent) IncludeLocal(command, output string) error {
	s := a.session
	next := *s
	text := fmt.Sprintf("Local Bash %s · untrusted output:\n%s", strconv.Quote(command), output)
	next.Messages = append(s.Messages, message{Role: "user", Content: text, LocalBash: true})
	next.Estimated = true

	next.ContextTokens = s.contextSize() + estimateTokens(next.Messages[len(s.Messages):])
	if !s.HasTurns() {
		next.Title = "Local Bash"
		next.ContextTokens = estimateTokens(next.Messages)
	}

	if err := next.save(); err != nil {
		clear(next.Messages[len(s.Messages):])
		return err
	}

	*s = next
	a.retry = nil
	a.idle = idleBudget{}

	return s.activateAt(a.clock())
}
