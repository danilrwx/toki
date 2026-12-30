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

type tools interface {
	Definitions() []mcp.Definition
	Prepare(string, string) (mcp.Prepared, error)
	Close()
}

type invocation struct {
	imageID int
	call
	child   *delegationCall
	command string
	remote  mcp.Prepared
}

var (
	errRemote             = errors.New("invalid MCP call")
	errAgentCall          = errors.New("invalid agent call")
	errDelegationDisabled = fmt.Errorf("%w: delegation disabled", errAgentCall)
	errAgentLimit         = fmt.Errorf("%w: agent turn limit reached", errAgentCall)
	errArguments          = errors.New("invalid Bash arguments")
)

func (a *Agent) commands(calls []call, remote tools, before, delegated int) ([]invocation, error) {
	seen := make(map[string]bool)

	var result []invocation

	for _, c := range calls {
		if c.ID == "" || seen[c.ID] || c.Type != "function" {
			return nil, errors.New("invalid tool call")
		}

		seen[c.ID] = true
		if c.Function.Name == "agent" && !a.delegation.Enabled {
			return nil, errDelegationDisabled
		}

		if c.Function.Name == "agent" {
			delegated++
			if delegated > a.delegation.PerTurn {
				return nil, errAgentLimit
			}

			child, err := a.prepareChild(c.Function.Arguments, before)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", errAgentCall, err)
			}

			result = append(result, invocation{call: c, child: child})

			continue
		}

		if c.Function.Name == "recall_image" {
			id, err := a.session.recallID(c.Function.Arguments)
			if err != nil {
				return nil, err
			}

			for _, prior := range result {
				if prior.imageID == id {
					return nil, fmt.Errorf("%w: duplicate screenshot ID", errRemote)
				}
			}

			result = append(result, invocation{call: c, imageID: id})

			continue
		}

		if c.Function.Name != "bash" {
			prepared, err := remote.Prepare(c.Function.Name, c.Function.Arguments)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", errRemote, err)
			}

			result = append(result, invocation{call: c, remote: prepared})

			continue
		}

		command, err := parseBash(c.Function.Arguments)
		if err != nil {
			return nil, err
		}

		result = append(result, invocation{call: c, command: command})
	}

	return result, nil
}

func parseBash(arguments string) (string, error) {
	var (
		args    map[string]json.RawMessage
		command string
	)
	switch {
	case json.Unmarshal([]byte(arguments), &args) != nil:
		return "", fmt.Errorf("%w: expected a JSON object", errArguments)
	case len(args) != 1 || args["command"] == nil:
		return "", fmt.Errorf("%w: expected only the command field", errArguments)
	case json.Unmarshal(args["command"], &command) != nil || strings.TrimSpace(command) == "" || strings.ContainsRune(command, 0):
		return "", fmt.Errorf("%w: command must be a non-empty string without NUL", errArguments)
	}

	return command, nil
}

func (a *Agent) SetServers(servers mcp.Servers) {
	if a.session != nil {
		servers = servers.InDirectory(a.session.paths.cwd)
	}

	a.newTools = func() tools { return mcp.New(servers) }
	a.remote = a.newTools()
}
