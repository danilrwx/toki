// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/mcp"
)

type taskTools struct {
	tools
	agent *Agent
}

func (t taskTools) Definitions() []mcp.Definition {
	return append(t.tools.Definitions(), mcp.Definition{
		Name:        "background",
		Description: "Run Bash only when the user requests background work or monitoring. Use start with command, or monitor with command and a literal match substring (once stops at the first match). Completion and matches arrive automatically. Do not poll. Use list, or status/output/stop with id. Output: limit bytes (4096 default, max 32768), offset bytes back from end, optional literal match on lines in preceding MiB.",
		Parameters:  json.RawMessage(`{"type":"object","required":["action"],"properties":{"action":{"type":"string","enum":["start","monitor","list","status","output","stop"]},"command":{"type":"string"},"match":{"type":"string"},"once":{"type":"boolean"},"id":{"type":"integer"},"limit":{"type":"integer","minimum":1,"maximum":32768},"offset":{"type":"integer","minimum":0}},"additionalProperties":false}`),
	})
}

func (t taskTools) Prepare(name, raw string) (mcp.Prepared, error) {
	if name != "background" {
		return t.tools.Prepare(name, raw)
	}

	var args struct {
		Action, Command, Match string
		Once                   bool
		ID                     int
		Limit                  *int
		Offset                 int64
	}

	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()

	if !json.Valid([]byte(raw)) || dec.Decode(&args) != nil {
		return mcp.Prepared{}, errors.New("invalid background arguments")
	}

	if args.Action != "output" && (args.Limit != nil || args.Offset != 0) {
		return mcp.Prepared{}, errors.New("limit and offset require output")
	}

	limit := taskPage
	if args.Limit != nil {
		limit = *args.Limit
	}

	switch args.Action {
	case "start", "monitor":
		if args.ID != 0 || strings.TrimSpace(args.Command) == "" || strings.ContainsRune(args.Command, 0) || len(args.Command) > 128<<10 || len(args.Match) > 512 || strings.ContainsAny(args.Match, "\r\n") || args.Action == "monitor" && strings.TrimSpace(args.Match) == "" || args.Action == "start" && (args.Match != "" || args.Once) {
			return mcp.Prepared{}, errors.New("expected command and, for monitor only, a literal match")
		}
	case "list":
		if args.ID != 0 || args.Command != "" || args.Once || args.Match != "" {
			return mcp.Prepared{}, errors.New("list takes no arguments")
		}
	case "output":
		if args.ID <= 0 || args.Command != "" || args.Once || limit < 1 || limit > taskMaxPage || args.Offset < 0 || len(args.Match) > 512 || strings.ContainsAny(args.Match, "\n\r") {
			return mcp.Prepared{}, errors.New("expected task id, optional limit (1-32768), nonnegative offset and literal match")
		}
	case "status", "stop":
		if args.ID <= 0 || args.Command != "" || args.Once || args.Match != "" {
			return mcp.Prepared{}, errors.New("expected only action and task id")
		}
	default:
		return mcp.Prepared{}, errors.New("expected start, monitor, list, status, output or stop")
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
			text, ok := jobs.Output(args.ID, args.Offset, limit, args.Match)
			if !ok {
				return mcp.Result{IsError: true, Text: text}, nil
			}

			return mcp.Result{Text: "Untrusted output tail:\n" + text}, nil
		case "list", "status":
			var lines []string

			now := t.agent.clock()

			for _, j := range jobs.List() {
				if args.Action == "list" || j.ID == args.ID {
					lines = append(lines, jobStatus(j, now))
				}
			}

			if len(lines) > 0 {
				return mcp.Result{Text: strings.Join(lines, "\n")}, nil
			}

			if args.Action == "list" {
				return mcp.Result{Text: "No background tasks."}, nil
			}
		}

		return mcp.Result{IsError: true, Text: "Task unavailable"}, nil
	}}, nil
}

func jobStatus(j TaskInfo, now time.Time) string {
	state := "running"

	end := j.Ended
	if end.IsZero() {
		end = now
	} else {
		state = fmt.Sprintf("exit %d", j.Exit)
	}

	switch {
	case j.Stopped:
		state = "stopped"
	case j.Failed:
		state = "failed"
	case j.Matched:
		state = "matched"
	}

	kind := "job"
	if j.Match != "" {
		kind = "monitor"
	}

	command := j.Command
	if PossibleSecret(command) {
		command = "[hidden]"
	}

	return fmt.Sprintf("%s %d: %s, elapsed %s, retained %d bytes, command %.120q", kind, j.ID, state, end.Sub(j.Started).Round(time.Second), j.Retained, command)
}
