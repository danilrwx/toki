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
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	command "github.com/urfave/cli/v3"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/skills"
	"github.com/danilrwx/toki/internal/terminal"
	"github.com/danilrwx/toki/internal/update"
)

func rootFlags() []command.Flag {
	return []command.Flag{
		&command.BoolFlag{Name: "resume", Local: true, Aliases: []string{"r"}, Usage: "Pick a session (Tab: all projects; latest with --print or ui.resume_last_viewed)"},
		&command.BoolFlag{Name: "continue", Local: true, Aliases: []string{"c"}, Usage: "Continue the last active session here, or start a new one"},
		&command.BoolFlag{Name: "print", Local: true, Aliases: []string{"p"}, Usage: "Read optional stdin and print the answer"},
		&command.BoolFlag{Name: "version", Local: true, Aliases: []string{"v"}, Usage: "Print the version"},
		&command.BoolFlag{Name: "no-color", Usage: "Disable terminal styling"},
		&command.StringFlag{Name: "config", Usage: "Read configuration from FILE"},
		&command.StringFlag{Name: "model", Local: true, Usage: "Select a model or alias"},
		&command.StringFlag{Name: "session", Local: true, Usage: "Continue a specific chat in this directory"},
		&command.StringSliceFlag{Name: "skill", Local: true, Usage: "Load a skill (repeatable)"},
	}
}

func rootFlag(root *command.Command, name string) command.Flag {
	for _, f := range root.Flags {
		if slices.Contains(f.Names(), name) {
			return f
		}
	}

	return nil
}

// Select a command tree, not argument values. urfave parses both trees.
// A chat-only tree prevents a prompt such as `tk -p login` becoming a login.
func serviceMode(args []string, root *command.Command) bool {
	for i := 0; i < len(args); i++ {
		word := args[i]
		if word == "--" {
			return false
		}

		if !strings.HasPrefix(word, "-") || word == "-" {
			return word == "completion" || root.Command(word) != nil
		}

		name, _, hasValue := strings.Cut(strings.TrimLeft(word, "-"), "=")

		flag := rootFlag(root, name)
		if local, ok := flag.(command.LocalFlag); ok && local.IsLocal() {
			return false
		}

		if doc, ok := flag.(command.DocGenerationFlag); ok && doc.TakesValue() && !hasValue {
			i++
		}
	}

	return true // Keep the command list in root help.
}

func (paths appPaths) run(ctx context.Context, args []string, version string, in *os.File, out, log io.Writer) error {
	root := paths.commandTree(version, in, out, log)
	// Native shells filter the last word unless completing --flag=value.
	if len(args) > 0 && args[len(args)-1] == completionFlag {
		words := args[:len(args)-1]
		if n := len(words); n > 0 && strings.HasPrefix(words[n-1], "--") && strings.Contains(words[n-1], "=") {
			return paths.complete(ctx, root, words[:n-1], words[n-1])
		}

		return paths.complete(ctx, root, words, "")
	}
	// Previously installed shell scripts also pass the partial word.
	if len(args) >= 2 && args[0] == "completion" && args[1] == "--words" {
		if len(args) == 2 {
			return nil
		}

		return paths.complete(ctx, root, args[2:len(args)-1], args[len(args)-1])
	}

	if serviceMode(args, root) {
		root.ConfigureShellCompletionCommand = configureCompletion
	} else {
		root.Commands = nil
	}

	return root.Run(ctx, append([]string{"tk"}, args...))
}

func (paths appPaths) commandTree(version string, in *os.File, out, log io.Writer) *command.Command {
	stop := 1
	root := &command.Command{
		Name: "tk", Usage: "Terminal coding agent", ShellComplete: completeNames,
		Description: "Chat: / commands · Tab complete · /model models · /profile UI and keys · Esc cancel\nBash and MCP run without confirmation or sandbox",
		ArgsUsage:   "[prompt]", Version: version, HideVersion: true,
		Flags: rootFlags(), Writer: out, ErrWriter: log,
		HideHelpCommand: true, DisableSliceFlagSeparator: true,
		StopOnNthArg: &stop, OnUsageError: usageError,
		Action: func(ctx context.Context, c *command.Command) error {
			if c.Bool("version") {
				fmt.Fprintln(out, "tk", version)
				return nil
			}

			return paths.conversation(ctx, c, in)
		},
	}
	root.Commands = paths.services(version, in, out, log)

	return root
}

// cmd/tk reports the error once on stderr. Do not mix help into print or JSON output.
func usageError(_ context.Context, _ *command.Command, err error, _ bool) error { return err }

func leaf(name, usage, args string, min, max int, action command.ActionFunc) *command.Command {
	return &command.Command{
		Name: name, Usage: usage, ArgsUsage: args, Action: action,
		HideHelpCommand: true, ShellComplete: completeNames, OnUsageError: usageError,
		ArgValidator: func(_ context.Context, c *command.Command) error {
			n := c.NArg()
			if n < min || max >= 0 && n > max {
				return errors.New(strings.TrimSpace("usage: " + c.FullName() + " " + c.ArgsUsage))
			}

			return nil
		},
	}
}

func group(name, usage string, children ...*command.Command) *command.Command {
	return &command.Command{
		Name: name, Usage: usage, Commands: children,
		HideHelpCommand: true, ShellComplete: completeNames, OnUsageError: usageError,
		Action: func(_ context.Context, c *command.Command) error {
			if c.Args().Present() {
				return fmt.Errorf("unknown %s command", name)
			}

			return command.ShowSubcommandHelp(c)
		},
	}
}

func (paths appPaths) optionalConfig(c *command.Command) (config.File, error) {
	explicit := c.String("config")

	cfg, err := paths.Inspect(paths.ConfigPath(explicit))
	if explicit == "" && errors.Is(err, os.ErrNotExist) {
		return config.File{}, nil
	}

	return cfg, err
}

func (paths appPaths) services(version string, in *os.File, out, log io.Writer) []*command.Command {
	account := func(ctx context.Context, c *command.Command) error {
		explicit := c.String("config")

		path := paths.ConfigPath(explicit)
		if explicit == "" {
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				if err := config.Create(path); err != nil {
					return err
				}
			}
		}

		cfg, err := paths.Read(path)
		if err != nil {
			return err
		}

		switch c.Name {
		case "login", "logout":
			return login(ctx, cfg, c.Name, c.Args().First(), in, log)
		case "providers":
			return providers(cfg, out, log)
		case "models":
			return models(ctx, cfg, c.Args().First(), c.Bool("refresh"), out, log)
		}

		return fmt.Errorf("unknown account command %q", c.Name)
	}
	signIn := leaf("login", "Sign in to a provider", "[PROVIDER]", 0, 1, account)
	signOut := leaf("logout", "Remove local provider credentials", "[PROVIDER]", 0, 1, account)

	listModels := leaf("models", "List model choices", "[PROVIDER]", 0, 1, account)
	for _, cmd := range []*command.Command{signIn, signOut, listModels} {
		cmd.ShellComplete = paths.completeProviders
	}

	listModels.Flags = []command.Flag{&command.BoolFlag{Name: "refresh", Usage: "Refresh the selected provider catalog"}}

	configs := group("config", "Inspect or edit configuration")
	for _, name := range []string{"show", "validate", "edit"} {
		configs.Commands = append(configs.Commands, leaf(name, name+" configuration", "", 0, 0, func(ctx context.Context, c *command.Command) error {
			return paths.configCommand(ctx, c.Name, c.String("config"), in, out, log)
		}))
	}

	sessions := group("sessions", "Manage chats in this directory")
	sessions.Flags = []command.Flag{&command.BoolFlag{Name: "json", Usage: "Use JSON for list or JSONL for export"}}

	for _, name := range []string{"list", "export", "remove", "prune"} {
		n := 0
		arg := ""

		if name == "export" || name == "remove" {
			n = 1
			arg = "ID"
		}

		child := leaf(name, name+" saved sessions", arg, n, n, func(_ context.Context, c *command.Command) error {
			return paths.sessions(c.Name, c.Args().First(), c.Bool("json"), c.Bool("apply"), c.Duration("older-than"), out)
		})
		if n == 1 {
			child.ShellComplete = paths.completeSessions
		}

		if name == "prune" {
			child.Flags = []command.Flag{&command.DurationFlag{Name: "older-than", Value: 30 * 24 * time.Hour, Usage: "Select chats older than this duration"}, &command.BoolFlag{Name: "apply", Usage: "Delete chats instead of previewing"}}
		}

		sessions.Commands = append(sessions.Commands, child)
	}

	importCmd := leaf("import", "Import local sessions from Pi, Claude Code or Codex CLI", "pi|claude|codex", 1, 1, func(ctx context.Context, c *command.Command) error {
		return paths.importChats(ctx, c.Args().First(), out)
	})
	export := leaf("export", "Export a saved conversation (latest by default)", "[ID]", 0, 1, func(_ context.Context, c *command.Command) error {
		id := c.Args().First()

		s, err := agent.OpenSessionAt(paths.Home, paths.Project, id == "")
		if err == nil && id != "" {
			s, err = s.OpenSaved(id)
		}

		if err != nil {
			return err
		}

		defer s.Close()

		return terminal.Export(s, c.String("format"), c.String("mode"), c.String("output"), out)
	})
	export.Flags = []command.Flag{&command.StringFlag{Name: "format", Value: "markdown", Usage: "markdown or html"}, &command.StringFlag{Name: "mode", Value: "conversation", Usage: "conversation, commands or full (includes tool results)"}, &command.StringFlag{Name: "output", Usage: "Create a new file instead of writing to stdout"}}
	usageCmd := leaf("usage", "Show local activity and token totals", "", 0, 0, func(_ context.Context, c *command.Command) error {
		period := c.String("period")
		if period != "" || c.Bool("all-projects") {
			return paths.periodUsage(out, period, c.Bool("all-projects"), c.Bool("json"))
		}

		return paths.usageCommand(c.Bool("json"), out)
	})
	usageCmd.Flags = []command.Flag{&command.BoolFlag{Name: "json", Usage: "Print JSON"}, &command.StringFlag{Name: "period", Usage: "today, week (7 days), month (30 days) or all"}, &command.BoolFlag{Name: "all-projects", Usage: "Combine all local projects"}}

	return []*command.Command{
		signIn, signOut,
		leaf("providers", "List provider connections", "", 0, 0, account), listModels,
		leaf("doctor", "Check the local setup without network calls", "", 0, 0, func(_ context.Context, _ *command.Command) error { return paths.doctor(version, out) }),
		leaf("whoami", "Show local authorization status", "", 0, 0, func(_ context.Context, _ *command.Command) error { return paths.whoami(out) }),
		leaf("update", "Check for a newer binary", "", 0, 0, func(ctx context.Context, c *command.Command) error {
			cfg, err := paths.optionalConfig(c)
			if err != nil {
				return err
			}

			tag, err := update.Run(ctx, version, false, cfg.Transport)
			if err != nil {
				return err
			}

			if tag == "" {
				fmt.Fprintln(out, "Already up to date · tk", version)
			} else {
				fmt.Fprintln(out, terminal.UpdateMessage(tag))
			}

			return nil
		}),
		configs, sessions, importCmd, export, usageCmd, paths.extensionCommands(out), paths.pluginCommands(out), paths.skillCommands(out),
	}
}

func (paths appPaths) extensionCommands(out io.Writer) *command.Command {
	action := func(ctx context.Context, c *command.Command) error {
		cfg, err := paths.optionalConfig(c)
		if err != nil {
			return err
		}

		return mcpCommand(ctx, cfg, paths.Config, c.Name, c.Args().First(), out)
	}

	m := group("mcp", "Manage MCP server connections", leaf("list", "List MCP servers", "", 0, 0, action))
	for _, name := range []string{"tools", "login", "logout"} {
		child := leaf(name, name+" MCP server", "SERVER", 1, 1, action)
		child.ShellComplete = paths.completeServers
		m.Commands = append(m.Commands, child)
	}

	m.Action = func(ctx context.Context, c *command.Command) error {
		if c.Args().Present() {
			return errors.New("unknown MCP command")
		}

		return mcpCommand(ctx, config.File{}, paths.Config, "list", "", out)
	}

	return m
}

func (paths appPaths) pluginCommands(out io.Writer) *command.Command {
	action := func(ctx context.Context, c *command.Command) error {
		return plugins(ctx, paths.Config, c.Name, c.Args(), out)
	}

	list := leaf("list", "List plugins", "[NAME ...]", 0, -1, action)
	update := leaf("update", "Update plugins", "[NAME ...]", 0, -1, action)

	remove := leaf("remove", "Remove a plugin", "NAME", 1, 1, action)
	for _, cmd := range []*command.Command{list, update, remove} {
		cmd.ShellComplete = paths.completePlugins
	}

	return group("plugins", "Manage Git plugins", leaf("install", "Install a plugin", "REPO [NAME]", 1, 2, action), list, update, remove)
}

func (paths appPaths) skillCommands(out io.Writer) *command.Command {
	action := func(ctx context.Context, c *command.Command) error {
		workspace := skills.Discover(filepath.Join(paths.Config, "skills"), paths.Home, paths.Project)
		return manage(ctx, workspace, c.Name, c.Args(), out)
	}

	info := leaf("info", "Inspect a skill", "NAME", 1, 1, action)
	update := leaf("update", "Update skills", "[NAME ...]", 0, -1, action)

	remove := leaf("remove", "Remove skills", "NAME ...", 1, -1, action)
	for _, cmd := range []*command.Command{info, update, remove} {
		cmd.ShellComplete = paths.completeSkills
	}

	return group("skills", "Manage available skills", leaf("install", "Install skills", "REPO [NAME ...]", 1, -1, action), leaf("list", "List skills", "", 0, 0, action), info, update, remove)
}
