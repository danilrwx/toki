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

	"github.com/danilrwx/toki/internal/skills"
	"github.com/danilrwx/toki/internal/update"
)

type options struct {
	print, resume, noColor, sessionSet bool
	config, sessionID, alias           string
	names                              []string
}

func rootFlags() []command.Flag {
	return []command.Flag{
		&command.BoolFlag{Name: "resume", Aliases: []string{"r", "continue", "c"}, Usage: "Continue the last session in this directory"},
		&command.BoolFlag{Name: "print", Aliases: []string{"p"}, Usage: "Read optional stdin and print the answer"},
		&command.BoolFlag{Name: "version", Aliases: []string{"v"}, Usage: "Print the version"},
		&command.BoolFlag{Name: "no-color", Usage: "Disable terminal styling"},
		&command.StringFlag{Name: "config", Usage: "Read configuration from FILE"},
		&command.StringFlag{Name: "model", Usage: "Select a model or alias"},
		&command.StringFlag{Name: "session", Usage: "Continue a specific chat in this directory"},
		&command.StringSliceFlag{Name: "skill", Usage: "Load a skill (repeatable)"},
	}
}

func readOptions(c *command.Command) options {
	return options{print: c.Bool("print"), resume: c.Bool("resume"), noColor: c.Bool("no-color"), sessionSet: c.IsSet("session"), config: c.String("config"), sessionID: c.String("session"), alias: c.String("model"), names: c.StringSlice("skill")}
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
			return root.Command(word) != nil
		}

		name, _, hasValue := strings.Cut(strings.TrimLeft(word, "-"), "=")
		switch name {
		case "print", "p", "resume", "r", "continue", "c", "model", "session", "skill", "version", "v":
			return false
		case "config":
			if !hasValue {
				i++
			}
		}
	}

	return true // Keep the command list in root help.
}

func (paths appPaths) run(ctx context.Context, args []string, version string, in *os.File, out, log io.Writer) error {
	// Internal shell protocol takes literal words, not CLI options.
	if len(args) >= 2 && args[0] == "completion" && args[1] == "--words" {
		return paths.completion(args[1:], out)
	}

	root := paths.commandTree(version, in, out, log)
	if !serviceMode(args, root) {
		root.Commands = nil
	}

	return root.Run(ctx, append([]string{"tk"}, args...))
}

func (paths appPaths) commandTree(version string, in *os.File, out, log io.Writer) *command.Command {
	stop := 1
	root := &command.Command{
		Name: "tk", Usage: "Terminal coding agent", ArgsUsage: "[prompt]", Version: version, HideVersion: true, Flags: rootFlags(), Writer: out, ErrWriter: log, HideHelpCommand: true, DisableSliceFlagSeparator: true, StopOnNthArg: &stop, OnUsageError: usageError,
		Action: func(ctx context.Context, c *command.Command) error {
			if c.Bool("version") {
				fmt.Fprintln(out, "tk", version)
				return nil
			}

			return paths.conversation(ctx, readOptions(c), c.Args().Slice(), version, in, out, log)
		},
	}
	root.Commands = paths.services(version, in, out, log)

	return root
}

// cmd/tk reports the error once on stderr. Do not mix help into print or JSON output.
func usageError(_ context.Context, _ *command.Command, err error, _ bool) error { return err }

func leaf(name, usage, args string, min, max int, action command.ActionFunc) *command.Command {
	return &command.Command{Name: name, Usage: usage, ArgsUsage: args, HideHelpCommand: true, OnUsageError: usageError, Action: func(ctx context.Context, c *command.Command) error {
		if o := readOptions(c); o.print || o.resume || o.sessionSet || o.alias != "" || len(o.names) > 0 {
			return errors.New("chat flags must precede the prompt, not a subcommand")
		}

		n := c.Args().Len()
		if n < min || max >= 0 && n > max {
			return fmt.Errorf("usage: %s %s", c.FullName(), args)
		}

		return action(ctx, c)
	}}
}

func group(name, usage string, children ...*command.Command) *command.Command {
	return &command.Command{Name: name, Usage: usage, Commands: children, HideHelpCommand: true, OnUsageError: usageError, Action: func(ctx context.Context, c *command.Command) error {
		if c.Args().Present() {
			return fmt.Errorf("unknown %s command", name)
		}

		return command.ShowSubcommandHelp(c)
	}}
}

func (paths appPaths) services(version string, in *os.File, out, log io.Writer) []*command.Command {
	config := func(c *command.Command, bootstrap bool) (configFile, error) {
		explicit := c.String("config")

		path := paths.configPath(explicit)
		if bootstrap && explicit == "" {
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				if err := createConfig(path); err != nil {
					return configFile{}, err
				}
			}
		}

		return paths.readConfig(path)
	}
	account := func(ctx context.Context, c *command.Command) error {
		cfg, err := config(c, true)
		if err != nil {
			return err
		}

		args := append([]string{c.Name}, c.Args().Slice()...)
		if c.Name == "login" || c.Name == "logout" {
			return cfg.login(ctx, args, in, log)
		}

		if c.Bool("refresh") {
			args = append(args, "--refresh")
		}

		return cfg.catalog(ctx, args, out, log)
	}
	models := leaf("models", "List model choices", "[PROVIDER]", 0, 1, account)
	models.Flags = []command.Flag{&command.BoolFlag{Name: "refresh", Usage: "Refresh the selected provider catalog"}}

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
		if name == "prune" {
			child.Flags = []command.Flag{&command.DurationFlag{Name: "older-than", Value: 30 * 24 * time.Hour, Usage: "Select chats older than this duration"}, &command.BoolFlag{Name: "apply", Usage: "Delete chats instead of previewing"}}
		}

		sessions.Commands = append(sessions.Commands, child)
	}

	usageCmd := leaf("usage", "Show saved usage in this directory", "", 0, 0, func(_ context.Context, c *command.Command) error { return paths.usageCommand(c.Bool("json"), out) })
	usageCmd.Flags = []command.Flag{&command.BoolFlag{Name: "json", Usage: "Print JSON"}}

	completion := group("completion", "Generate shell completion")
	for _, name := range []string{"bash", "zsh", "fish"} {
		completion.Commands = append(completion.Commands, leaf(name, "Generate "+name+" completion", "", 0, 0, func(_ context.Context, c *command.Command) error { return paths.completion([]string{c.Name}, out) }))
	}

	return []*command.Command{
		leaf("login", "Sign in to a provider", "[PROVIDER]", 0, 1, account),
		leaf("logout", "Remove local provider credentials", "[PROVIDER]", 0, 1, account),
		leaf("providers", "List provider connections", "", 0, 0, account), models,
		leaf("doctor", "Check the local setup without network calls", "", 0, 0, func(_ context.Context, _ *command.Command) error { return paths.doctor(nil, version, out) }),
		leaf("whoami", "Show local authorization status", "", 0, 0, func(_ context.Context, _ *command.Command) error { return paths.whoami(nil, out) }),
		leaf("update", "Check for a newer binary", "", 0, 0, func(ctx context.Context, _ *command.Command) error {
			tag, err := update.Run(ctx, version, false)
			if err != nil {
				return err
			}

			if tag == "" {
				fmt.Fprintln(out, "Already up to date · tk", version)
			} else {
				fmt.Fprintln(out, updateMessage(tag))
			}

			return nil
		}),
		configs, sessions, usageCmd, completion, paths.extensionCommands(out), paths.pluginCommands(out), paths.skillCommands(out),
	}
}

func (paths appPaths) extensionCommands(out io.Writer) *command.Command {
	action := func(ctx context.Context, c *command.Command) error {
		return mcpCommand(ctx, paths.config, append([]string{c.Name}, c.Args().Slice()...), out)
	}

	m := group("mcp", "Manage MCP server connections", leaf("list", "List MCP servers", "", 0, 0, action))
	for _, name := range []string{"tools", "login", "logout"} {
		m.Commands = append(m.Commands, leaf(name, name+" MCP server", "SERVER", 1, 1, action))
	}

	m.Action = func(ctx context.Context, c *command.Command) error {
		if c.Args().Present() {
			return errors.New("unknown MCP command")
		}

		return mcpCommand(ctx, paths.config, nil, out)
	}

	return m
}

func (paths appPaths) pluginCommands(out io.Writer) *command.Command {
	action := func(ctx context.Context, c *command.Command) error {
		return plugins(ctx, paths.config, append([]string{c.Name}, c.Args().Slice()...), out)
	}

	return group("plugins", "Manage Git plugins", leaf("install", "Install a plugin", "REPO [NAME]", 1, 2, action), leaf("list", "List plugins", "[NAME ...]", 0, -1, action), leaf("update", "Update plugins", "[NAME ...]", 0, -1, action), leaf("remove", "Remove a plugin", "NAME", 1, 1, action))
}

func (paths appPaths) skillCommands(out io.Writer) *command.Command {
	action := func(ctx context.Context, c *command.Command) error {
		workspace := skills.Discover(filepath.Join(paths.config, "skills"), paths.home, paths.project)
		return manage(ctx, workspace, append([]string{c.Name}, c.Args().Slice()...), out)
	}

	return group("skills", "Manage available skills", leaf("install", "Install skills", "REPO [NAME ...]", 1, -1, action), leaf("list", "List skills", "", 0, 0, action), leaf("info", "Inspect a skill", "NAME", 1, 1, action), leaf("update", "Update skills", "[NAME ...]", 0, -1, action), leaf("remove", "Remove skills", "NAME ...", 1, -1, action))
}

// Parse already typed words using a copy of the real tree with inert actions.
// No handler, profile refresh or network operation can run on Tab.
func (paths appPaths) completionState(words []string) (*command.Command, bool) {
	if slices.Contains(words, "--") {
		return nil, false
	}

	tree := paths.commandTree("completion", nil, io.Discard, io.Discard)

	service := serviceMode(words, tree)
	if !service {
		tree.Commands = nil
	}

	var (
		selected *command.Command
		disable  func(*command.Command)
	)

	disable = func(c *command.Command) {
		c.Action = func(_ context.Context, c *command.Command) error { selected = c; return nil }
		for _, child := range c.Commands {
			disable(child)
		}
	}
	disable(tree)

	err := tree.Run(context.Background(), append([]string{"tk"}, words...))
	if err != nil || selected != nil && selected.Bool("version") {
		return nil, service
	}

	return selected, service
}
