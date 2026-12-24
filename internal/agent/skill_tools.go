// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/danilrwx/toki/internal/mcp"
)

type SkillLoader func([]string) (string, error)

func (a *Agent) SetSkillLoader(load SkillLoader) { a.loadSkills = load }

func (a *Agent) turnTools() tools {
	if a.loadSkills == nil {
		return a.remote
	}

	return skillTools{a.remote, a.loadSkills}
}

type skillTools struct {
	tools
	load SkillLoader
}

func (t skillTools) Definitions() []mcp.Definition {
	return append(t.tools.Definitions(), mcp.Definition{
		Name: "skill", Description: "Read one or more skills by name.",
		Parameters: json.RawMessage(`{"type":"object","required":["names"],"properties":{"names":{"type":"array","items":{"type":"string"},"minItems":1}},"additionalProperties":false}`),
	})
}

func (t skillTools) Prepare(name, raw string) (mcp.Prepared, error) {
	if name != "skill" {
		return t.tools.Prepare(name, raw)
	}

	var (
		args  map[string]json.RawMessage
		names []string
	)
	if json.Unmarshal([]byte(raw), &args) != nil || len(args) != 1 || json.Unmarshal(args["names"], &names) != nil || len(names) == 0 {
		return mcp.Prepared{}, errors.New("expected a nonempty names array")
	}

	for _, n := range names {
		if strings.TrimSpace(n) == "" || strings.ContainsAny(n, "/\\\x00") {
			return mcp.Prepared{}, errors.New("expected skill names, not paths")
		}
	}

	return mcp.Prepared{Name: name, Run: func(ctx context.Context) (mcp.Result, error) {
		if err := ctx.Err(); err != nil {
			return mcp.Result{}, err
		}

		text, err := t.load(names)
		if err != nil {
			return mcp.Result{Text: err.Error(), IsError: true}, nil //nolint:nilerr // A catalog rejection is a tool result.
		}

		return mcp.Result{Text: text}, nil
	}}, nil
}

// A skill command is a complete Bash tool input. Never pass its arguments
// to the shell, even if the catalog rejects them.
func (a *Agent) skillCommand(ctx context.Context, load SkillLoader, names []string) (shellOutput, error) {
	if err := ctx.Err(); err != nil {
		return shellOutput{}, err
	}

	text, err := load(names)

	if ctx.Err() != nil {
		return shellOutput{}, ctx.Err()
	}

	if err != nil {
		return shellOutput{ExitCode: 1, Text: err.Error()}, nil //nolint:nilerr // Report a catalog rejection as a failed command.
	}

	out := &limitedOutput{dir: a.outputDir}
	_, _ = out.Write([]byte(text))

	return out.shellResult(0), nil
}
