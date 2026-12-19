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
	"strings"

	"github.com/danilrwx/toki/internal/mcp"
)

type invocation struct {
	call
	command string
}

var errArguments = errors.New("invalid Bash arguments")

func commands(calls []call, remote *mcp.Tools) ([]invocation, error) {
	seen := make(map[string]bool)

	var result []invocation

	for _, c := range calls {
		if c.ID == "" || seen[c.ID] || c.Type != "function" {
			return nil, errors.New("invalid tool call")
		}

		seen[c.ID] = true
		if c.Function.Name != "bash" {
			if !remote.Known(c.Function.Name) {
				return nil, errors.New("unknown tool; use tool_search before calling MCP tools")
			}

			var args map[string]json.RawMessage
			if json.Unmarshal([]byte(c.Function.Arguments), &args) != nil || args == nil {
				return nil, errors.New("invalid MCP arguments")
			}

			result = append(result, invocation{call: c})

			continue
		}

		var (
			args    map[string]json.RawMessage
			command string
		)
		switch {
		case json.Unmarshal([]byte(c.Function.Arguments), &args) != nil:
			return nil, fmt.Errorf("%w: expected a JSON object", errArguments)
		case len(args) != 1 || args["command"] == nil:
			return nil, fmt.Errorf("%w: expected only the command field", errArguments)
		case json.Unmarshal(args["command"], &command) != nil || strings.TrimSpace(command) == "" || strings.ContainsRune(command, 0):
			return nil, fmt.Errorf("%w: command must be a non-empty string without NUL", errArguments)
		}

		result = append(result, invocation{call: c, command: command})
	}

	return result, nil
}
