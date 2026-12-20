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

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/terminal"
)

const (
	configHelp   = "usage: tk config [--config FILE] show|validate|edit"
	sessionsHelp = "usage: tk sessions [--json] list | export ID | remove ID | prune [--older-than 720h] [--apply]"
)

func (paths appPaths) configCommand(ctx context.Context, action, path string, in io.Reader, out, log io.Writer) error {
	file := paths.ConfigPath(path)

	switch action {
	case "edit":
		editor := strings.Fields(os.Getenv("VISUAL"))
		if len(editor) == 0 {
			editor = strings.Fields(os.Getenv("EDITOR"))
		}

		if len(editor) == 0 {
			return errors.New("set VISUAL or EDITOR first")
		}

		abs, err := filepath.Abs(file)
		if err != nil {
			return err
		}

		if _, err := os.Stat(abs); errors.Is(err, os.ErrNotExist) {
			if err := config.Create(abs); err != nil {
				return err
			}
		}

		cmd := exec.CommandContext(ctx, editor[0], append(editor[1:], abs)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, log

		return cmd.Run()
	case "show", "validate":
		cfg, err := paths.Inspect(file)
		if err != nil {
			if action == "show" {
				return errors.New("configuration missing or invalid · tk config validate")
			}

			return fmt.Errorf("invalid or missing config: %w", err)
		}

		if _, err := mcp.Load(paths.Config); err != nil {
			if action == "show" {
				return errors.New("invalid MCP configuration · tk config validate")
			}

			return fmt.Errorf("invalid MCP configuration: %w", err)
		}

		if action == "validate" {
			fmt.Fprintln(out, "Configuration valid")
			return nil
		}
		// A whitelist, not a redacted copy of arbitrary input YAML.
		fmt.Fprintf(out, "Default model: %s\nContext budget: %s\nCache retention: %s\nCache keepalive: %t\nWelcome screen: %t\nAutomatic updates: %t\nSubscription refresh: %t\n", strings.Map(terminal.Clean, cfg.Default), cfg.Context.Budget.String(), retentionName(cfg.Cache.Retention), cfg.Cache.KeepaliveEnabled(), cfg.WelcomeEnabled(), cfg.UpdatesEnabled(), cfg.RefreshLimits())
		fmt.Fprintln(out, "Providers:")

		for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
			p := cfg.Providers[name]
			fmt.Fprintf(out, "  %s · %s · %s\n", name, p.Auth, p.API)
		}

		return nil
	default:
		return errors.New(configHelp)
	}
}

func (paths appPaths) doctor(args []string, version string, out io.Writer) error {
	if len(args) != 0 {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			fmt.Fprintln(out, "usage: tk doctor (local checks only)")
			return nil
		}

		return errors.New("usage: tk doctor")
	}

	fmt.Fprintf(out, "Toki %s · %s/%s\n", version, runtime.GOOS, runtime.GOARCH)

	for _, tool := range []string{"bash", "git", "ssh-add", "codex"} {
		_, err := exec.LookPath(tool)
		fmt.Fprintf(out, "%-12s %s\n", tool, availability(err == nil))
	}

	info, err := os.Stat(os.Getenv("SSH_AUTH_SOCK"))
	fmt.Fprintf(out, "SSH socket   %s\n", availability(err == nil && info.Mode()&os.ModeSocket != 0))

	cfg, err := paths.Inspect(paths.ConfigPath(""))
	if err != nil {
		fmt.Fprintln(out, "Config       missing or invalid · tk config validate")
	} else {
		fmt.Fprintln(out, "Config       valid")
		writeAuth(out, cfg)
	}

	servers, err := mcp.Load(paths.Config)
	if err != nil {
		fmt.Fprintln(out, "MCP          invalid configuration")
	} else {
		for _, name := range slices.Sorted(maps.Keys(servers)) {
			s := servers[name]
			if s.Disabled {
				continue
			}

			state := "configured"
			if s.URL != "" && s.OAuthSaved(name) {
				state = "OAuth saved"
			}

			fmt.Fprintf(out, "MCP %-8s %s\n", name, state)
		}
	}

	base, err := agent.OpenSessionAt(paths.Home, paths.Project, false)
	if err == nil {
		if list, err := base.List(); err == nil {
			fmt.Fprintf(out, "Sessions     %d here\n", len(list))
		}
	}

	return nil
}

func availability(ok bool) string {
	if ok {
		return "found"
	}

	return "not found"
}

func writeAuth(out io.Writer, cfg config.File) {
	for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
		p := cfg.Providers[name]
		if state := p.Status(name); state != "" {
			fmt.Fprintf(out, "%-12s %s · %s\n", name, p.Auth, state)
		}
	}
}

func (paths appPaths) whoami(args []string, out io.Writer) error {
	if len(args) != 0 {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			fmt.Fprintln(out, "usage: tk whoami")
			return nil
		}

		return errors.New("usage: tk whoami")
	}

	cfg, err := paths.Inspect(paths.ConfigPath(""))
	if err != nil {
		return errors.New("configuration missing or invalid · tk config validate")
	}

	fmt.Fprintln(out, "Local provider credentials (not verified with the provider):")
	writeAuth(out, cfg)

	return nil
}

func (paths appPaths) sessions(action, id string, asJSON, apply bool, age time.Duration, out io.Writer) error {
	base, err := agent.OpenSessionAt(paths.Home, paths.Project, false)
	if err != nil {
		return err
	}

	switch action {
	case "list":
		list, err := base.List()
		if err != nil {
			return err
		}

		if asJSON {
			return json.NewEncoder(out).Encode(list)
		}

		for _, s := range list {
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", s.ID, s.Updated.Format("2006-01-02 15:04"), strings.Map(terminal.Clean, s.Alias), strings.Map(terminal.Clean, s.Title))
		}
	case "export":
		s, err := base.OpenSaved(id)
		if err != nil {
			return err
		}
		defer s.Close()

		enc := json.NewEncoder(out)

		for entry := range s.Transcript {
			kind := map[agent.EntryKind]string{agent.UserEntry: "User", agent.AnswerEntry: "Assistant", agent.FailureEntry: "Error", agent.ModelEntry: "Model", agent.CommandEntry: "Command"}[entry.Kind]
			if asJSON {
				err = enc.Encode(struct {
					Kind    string `json:"kind"`
					Text    string `json:"text"`
					Images  int    `json:"images,omitempty"`
					RanTool bool   `json:"ran_tool,omitempty"`
				}{kind, entry.Text, len(entry.Images), entry.RanTool})
			} else {
				_, err = fmt.Fprintf(out, "### %s\n\n%s\n\n", kind, strings.Map(terminal.Clean, entry.Text))
			}

			if err != nil {
				return err
			}
		}
	case "remove":
		if asJSON {
			return errors.New(sessionsHelp)
		}

		return base.RemoveSaved(id)
	case "prune":
		if age <= 0 || asJSON {
			return errors.New(sessionsHelp)
		}

		list, err := base.List()
		if err != nil {
			return err
		}

		cutoff := time.Now().Add(-age)
		for _, s := range list {
			if !s.Updated.Before(cutoff) {
				continue
			}

			if apply {
				removed, err := base.PruneSaved(s.ID, cutoff)
				if err != nil {
					return fmt.Errorf("%s: %w", s.ID, err)
				}

				if !removed {
					continue
				}
			}

			fmt.Fprintln(out, s.ID)
		}
	default:
		return errors.New(sessionsHelp)
	}

	return nil
}

func (paths appPaths) usageCommand(asJSON bool, out io.Writer) error {
	base, err := agent.OpenSessionAt(paths.Home, paths.Project, false)
	if err != nil {
		return err
	}

	list, err := base.List()
	if err != nil {
		return err
	}

	type row struct {
		ID    string      `json:"id"`
		Usage agent.Usage `json:"usage"`
	}

	rows := make([]row, 0, len(list))
	for _, s := range list {
		u, err := s.Usage()
		if err != nil {
			return err
		}

		rows = append(rows, row{s.ID, u})
	}

	totals := make([]agent.Usage, 0, len(rows))
	for _, r := range rows {
		totals = append(totals, r.Usage)
	}

	total := agent.SumUsage(totals)
	if asJSON {
		return json.NewEncoder(out).Encode(struct {
			Total    agent.Usage `json:"total"`
			Sessions []row       `json:"sessions"`
		}{total, rows})
	}

	fmt.Fprintf(out, "Current directory · %d saved sessions\n%s\n", len(rows), terminal.UsageReport(total, agent.Usage{}))

	for _, r := range rows {
		fmt.Fprintf(out, "%s\n%s\n", r.ID, terminal.UsageReport(r.Usage, agent.Usage{}))
	}

	return nil
}

func retentionName(name string) string {
	if name == "" {
		return "auto"
	}

	return name
}

func (paths appPaths) periodUsage(out io.Writer, period string, all, asJSON bool) error {
	if period == "" {
		period = "all"
	}

	i := terminal.PeriodIndex(period)
	if i < 0 {
		return fmt.Errorf("unknown period: use today, week, month or all")
	}

	base, err := agent.OpenSessionAt(paths.Home, paths.Project, false)
	if err != nil {
		return err
	}

	log, err := base.ActivityLog(all)
	if err != nil {
		return err
	}

	now := time.Now()
	window := terminal.Periods[i]

	summary := log.Summary(now, window.Days, all)
	if asJSON {
		return json.NewEncoder(out).Encode(summary)
	}

	_, err = fmt.Fprintln(out, strings.Join(window.ActivityLines(76, summary, now, all, true), "\n"))

	return err
}
