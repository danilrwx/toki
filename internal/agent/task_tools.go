// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/danilrwx/toki/internal/mcp"
)

type taskTools struct {
	tools
	agent *Agent
}

func (t taskTools) Definitions() []mcp.Definition {
	return append(t.tools.Definitions(), mcp.Definition{Name: "background", Description: "Run Bash only when the user requests background work or monitoring. Use start with command, or monitor with command and a literal match substring (once stops at the first match). Completion and matches arrive automatically. Do not poll. Use output or stop with id.", Parameters: json.RawMessage(`{"type":"object","required":["action"],"properties":{"action":{"type":"string","enum":["start","monitor","output","stop"]},"command":{"type":"string"},"match":{"type":"string"},"once":{"type":"boolean"},"id":{"type":"integer"}},"additionalProperties":false}`)})
}

func (t taskTools) Prepare(name, raw string) (mcp.Prepared, error) {
	if name != "background" {
		return t.tools.Prepare(name, raw)
	}

	var args struct {
		Action, Command, Match string
		Once                   bool
		ID                     int
	}

	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()

	if !json.Valid([]byte(raw)) || dec.Decode(&args) != nil {
		return mcp.Prepared{}, errors.New("invalid background arguments")
	}

	switch args.Action {
	case "start", "monitor":
		if args.ID != 0 || strings.TrimSpace(args.Command) == "" || strings.ContainsRune(args.Command, 0) || len(args.Command) > 128<<10 || len(args.Match) > 512 || strings.ContainsAny(args.Match, "\r\n") || args.Action == "monitor" && strings.TrimSpace(args.Match) == "" || args.Action == "start" && (args.Match != "" || args.Once) {
			return mcp.Prepared{}, errors.New("expected command and, for monitor only, a literal match")
		}
	case "output", "stop":
		if args.ID <= 0 || args.Command != "" || args.Once || args.Match != "" {
			return mcp.Prepared{}, errors.New("expected only action and task id")
		}
	default:
		return mcp.Prepared{}, errors.New("expected start, monitor, output or stop")
	}

	return mcp.Prepared{Name: name, Run: func(ctx context.Context) (mcp.Result, error) {
		if ctx.Err() != nil {
			return mcp.Result{}, ctx.Err()
		}

		jobs := t.agent.tasks

		switch args.Action {
		case "start", "monitor":
			j, err := jobs.launch(systemShell{dir: t.agent.session.paths.cwd}, args.Command, args.Match, args.Once, false, t.agent.shellEnvironment())
			if err != nil {
				return mcp.Result{}, err
			}

			return mcp.Result{Text: fmt.Sprintf("Started background task %d. Do not poll. Wait for automatic notification.", j.ID)}, nil
		case "stop":
			if jobs.Stop(args.ID) {
				return mcp.Result{Text: "Stopping"}, nil
			}
		case "output":
			for _, j := range jobs.List() {
				if j.ID == args.ID {
					if PossibleSecret(j.Output) {
						return mcp.Result{IsError: true, Text: "Possible secret. Output withheld."}, nil
					}

					return mcp.Result{Text: "Untrusted output tail:\n" + j.Output[max(0, len(j.Output)-4096):]}, nil
				}
			}
		}

		return mcp.Result{IsError: true, Text: "Task unavailable"}, nil
	}}, nil
}
