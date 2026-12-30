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

// Package cli parses commands and starts print or interactive sessions.
package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/term"
	command "github.com/urfave/cli/v3"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/diag"

	"github.com/danilrwx/toki/internal/skills"
	"github.com/danilrwx/toki/internal/terminal"
	"github.com/danilrwx/toki/internal/tui"
)

type appPaths struct{ config.Paths }

func Run(ctx context.Context, args []string, version string, in *os.File, out, log io.Writer) error {
	paths, err := config.LocalPaths()
	if err != nil {
		return err
	}

	return (appPaths{paths}).run(ctx, args, version, in, out, log)
}

type sessionMode uint8

const (
	newChat sessionMode = iota
	openByID
	pickChat
	requireLatest
	continueChat
)

// A script or a prompt must never be redirected to another chat on contention.
type sessionRequest struct {
	id                              string
	resume, cont                    bool
	interactive, prompt, lastViewed bool
}

func (r sessionRequest) mode() (sessionMode, error) {
	switch {
	case r.id != "" && (r.resume || r.cont) || r.resume && r.cont:
		return newChat, errors.New("choose only one of --session ID, --resume or --continue")
	case r.id != "":
		return openByID, nil
	case r.resume && r.interactive && !r.lastViewed:
		if r.prompt {
			return newChat, errors.New("use --continue with a prompt, or --session ID for a specific chat")
		}

		return pickChat, nil
	case r.cont && !r.lastViewed:
		return continueChat, nil
	case r.resume || r.cont:
		return requireLatest, nil
	default:
		return newChat, nil
	}
}

func (r sessionRequest) open(ctx context.Context, paths appPaths, in, out *os.File, mouseEnabled bool, scrollLines int) (*agent.Session, error) {
	mode, err := r.mode()
	if err != nil {
		return nil, err
	}

	base, err := agent.OpenSessionAt(paths.Home, paths.Project, mode == continueChat || mode == requireLatest)
	notice := ""

	if mode == continueChat && errors.Is(err, agent.ErrNoSession) {
		return agent.OpenSessionAt(paths.Home, paths.Project, false)
	}

	if mode == continueChat && errors.Is(err, agent.ErrSessionBusy) && r.interactive && !r.prompt {
		mode = pickChat
		notice = "Last session is open elsewhere. Choose another or press Esc."
		base, err = agent.OpenSessionAt(paths.Home, paths.Project, false)
	}

	if err != nil {
		return nil, err
	}

	switch mode {
	case pickChat:
		return tui.PickSession(ctx, in, out, base, mouseEnabled, scrollLines, notice)
	case openByID:
		return base.OpenSaved(r.id)
	default:
		return base, nil
	}
}

func (paths appPaths) conversation(ctx context.Context, c *command.Command, in *os.File) error {
	home, root := paths.Home, paths.Config
	out, log := c.Writer, c.ErrWriter
	print := c.Bool("print")
	alias, sessionID, names := c.String("model"), c.String("session"), c.StringSlice("skill")

	if c.NArg() > 1 {
		return errors.New("expected one prompt; quote prompts with spaces")
	}

	if c.IsSet("session") && sessionID == "" {
		return errors.New("missing session ID")
	}

	customConfig := c.String("config")

	cfg, err := paths.Read(paths.ConfigPath(customConfig))
	if err != nil {
		return err
	}

	cfg.NoColor = c.Bool("no-color") || os.Getenv("NO_COLOR") != ""

	info, err := in.Stat()
	if err != nil {
		return err
	}

	isTerminal := info.Mode()&os.ModeCharDevice != 0
	if !print && !isTerminal {
		return errors.New("stdin is not a terminal; use --print to read a prompt from stdin or --help for usage")
	}

	input := c.Args().First()

	if print && !isTerminal {
		const limit = 1 << 20

		data, err := io.ReadAll(io.LimitReader(in, limit+1))
		if err != nil {
			return err
		}

		if len(data) > limit || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			return errors.New("expected UTF-8 stdin up to 1 MiB")
		}

		if len(data) > 0 {
			input += "\n\nstdin (data):\n" + string(data)
		}
	}

	if print && input == "" {
		return errors.New("missing prompt or stdin")
	}

	file, tty := out.(*os.File)
	interactive := tty && !print && term.IsTerminal(in.Fd()) && term.IsTerminal(file.Fd())
	request := sessionRequest{id: sessionID, resume: c.Bool("resume"), cont: c.Bool("continue"), interactive: interactive, prompt: input != "", lastViewed: cfg.OpenPolicy().SelectOnOpen}

	session, err := request.open(ctx, paths, in, file, cfg.UI.Mouse == nil || *cfg.UI.Mouse, cfg.UI.ScrollLines)
	if err != nil || session == nil {
		return err
	}

	cfg.Paths.Project = session.WorkingDirectory()
	workspace := skills.Discover(filepath.Join(root, "skills"), home, cfg.Paths.Project)

	workspace.Usage = skills.UsageStore{Path: filepath.Join(paths.Cache, "toki", "skill-usage.json"), Chat: session.ID()}
	if session.DirectoryFallback() {
		fmt.Fprintf(log, "Worktree unavailable · using %s\n", cfg.Paths.Project)
	}

	resume := session.Saved()
	defer session.Close()

	if alias == "" && session.NeedsImportModel() {
		return errors.New("choose a model for this imported chat in /resume or specify --model")
	}

	if alias == "" {
		alias = session.Alias
	}

	cfg.Servers, err = cfg.LoadServers(root)
	if err != nil {
		return err
	}

	onExit := func(s *agent.Session) { printResume(log, s, customConfig) }

	if interactive {
		cfg.Version = c.Version
		cfg.LoadCatalogs()
	}

	// An unconfigured template can still open the picker after a first login.
	if interactive && alias == "" && input == "" && len(names) == 0 && cfg.Models[cfg.Default].ID == "YOUR_MODEL_ID" {
		delete(cfg.Models, cfg.Default)

		input = "/login "

		for _, m := range cfg.Models {
			if m.ID != "YOUR_MODEL_ID" {
				input = "/model "
				break
			}
		}

		return tui.Run(ctx, in, file, session, cfg, agent.Model{}, "", input, workspace, names, onExit)
	}

	model, alias, err := cfg.SelectModel(alias)
	if err != nil {
		return err
	}

	if session.NeedsImportModel() {
		if err := session.BindImport(model, alias); err != nil {
			return err
		}
	}

	if interactive {
		return tui.Run(ctx, in, file, session, cfg, model, alias, input, workspace, names, onExit)
	}

	var catalogs skills.Catalogs
	defer func() { _ = catalogs.Close() }()

	workspace, err = catalogs.Prepare(workspace, cfg.Skills.Discovery)
	if err != nil {
		return err
	}

	workspace.Tool, workspace.Command = cfg.BindSkills(workspace.SkillDir, workspace.Load)

	instructions, err := workspace.Startup(names)
	if err != nil {
		return err
	}

	emit := func(event agent.ToolEvent) {
		if event.Commentary != "" {
			fmt.Fprintln(log, strings.Map(terminal.Clean, event.Commentary))
			return
		}

		if event.Compacted != nil {
			fmt.Fprintln(log, terminal.CompactionLabel(*event.Compacted))
		} else if event.Name == "agent" {
			fmt.Fprintf(log, "Agent a%d\n", event.ChildID)
		} else if event.Name == "bash" {
			fmt.Fprintf(log, "$ %q\n", event.Command)
		} else {
			fmt.Fprintf(log, "MCP %s\n", event.Name)
		}
	}

	a, err := session.StartWithPolicy(model, alias, emit, instructions, cfg.OpenPolicy())
	if err != nil {
		return err
	}

	if logFile := diag.OpenFileLog(paths.Cache); logFile != nil {
		defer logFile.Close()

		a.OnDiagnostic(logFile.Write)
	}

	a.Configure(cfg.AgentSettings(alias))

	if !print {
		defer printResume(log, session, customConfig)
	}

	if resume && !print {
		question, answer := session.Last()
		fmt.Fprintf(log, "Resumed · %s\n❯ %s\n%s\n", alias, strings.Map(terminal.Clean, question), strings.Map(terminal.Clean, answer))
	}

	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, 1<<20)

	for {
		if input != "" {
			if strings.HasPrefix(input, "!!") {
				return errors.New("!! commands require an interactive chat")
			}

			if agent.PossibleSecret(input) {
				return errors.New("possible secret in prompt or stdin; remove it before sending")
			}

			answer, err := a.Turn(ctx, input)

			if warning := session.TakeSelectionError(); warning != nil {
				fmt.Fprintln(log, terminal.SelectionWarning(warning))
			}

			if err != nil {
				return terminal.RequestError(err)
			}

			if _, err := fmt.Fprintln(out, strings.Map(terminal.Clean, answer)); err != nil {
				return err
			}
		}

		if print {
			return nil
		}

		fmt.Fprintf(log, "\n%s › ", alias)

		if !scanner.Scan() {
			fmt.Fprintln(log)
			return scanner.Err()
		}

		input = scanner.Text()
		if input == "/exit" {
			fmt.Fprintln(log)
			return nil
		}

		if tui.IsSlashCommand(strings.TrimSpace(input)) {
			fmt.Fprintln(log, "Slash commands require an interactive terminal. /exit quits.")

			input = ""
		}
	}
}

func manage(ctx context.Context, workspace skills.Workspace, action string, args command.Args, out io.Writer) error {
	dir := workspace.Root

	var (
		names []string
		err   error
	)

	switch action {
	case "info":
		meta, err := workspace.SkillInfo(args.First())
		if err != nil {
			return err
		}

		fmt.Fprintf(out, "source: %s\n", meta.Source)

		if meta.Commit != "" {
			fmt.Fprintf(out, "commit: %s\n", meta.Commit)
		}

		return nil
	case "update":
		names, err = (skills.Installer{}).Update(ctx, dir, args.Slice())
	case "remove":
		names, err = skills.Remove(dir, args.Slice())
	case "list":
		names, err = workspace.Available()
	case "install":
		names, err = (skills.Installer{}).Install(ctx, dir, args.First(), args.Tail())
	default:
		return fmt.Errorf("unknown skills command %q", action)
	}

	for _, name := range names {
		fmt.Fprintln(out, name)
	}

	return err
}

func printResume(w io.Writer, s *agent.Session, config string) {
	if !s.Saved() {
		return
	}

	bin := os.Args[0]
	if strings.IndexFunc(bin+config, unicode.IsControl) >= 0 {
		fmt.Fprintln(w, "Session:", s.ID())
		return
	}

	quote := func(arg string) string {
		if strings.IndexFunc(arg, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/._-", r)
		}) < 0 {
			return arg
		}

		return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
	}

	prefix := ""
	if cwd, err := os.Getwd(); err == nil && cwd != s.ProjectDirectory() && s.ProjectDirectory() != "" {
		prefix = "cd -- " + quote(s.ProjectDirectory()) + " && "

		if strings.ContainsRune(bin, filepath.Separator) && !filepath.IsAbs(bin) {
			bin = filepath.Join(cwd, bin)
		}

		if config != "" && !filepath.IsAbs(config) {
			config = filepath.Join(cwd, config)
		}
	}

	command := prefix + quote(bin) + " --session " + s.ID()
	if config != "" {
		command += " --config " + quote(config)
	}

	fmt.Fprintf(w, "Chat saved. To continue, run:\n%s\n", command)
}
