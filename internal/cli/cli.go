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

// Package cli handles Toki's terminal and print modes.
package cli

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/term"
	"go.yaml.in/yaml/v3"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/skills"
)

const usage = `usage: tk [-r | --session ID] [-p] [--model alias|provider/id] [--config file] [--skill name]... [prompt]
       tk login|logout [provider]
       tk providers
       tk models [provider [--refresh]]
       tk plugins install REPO [NAME]
       tk plugins list|update [NAME ...]
       tk plugins remove NAME
       tk mcp list
       tk mcp tools|login|logout SERVER
       tk skills install REPO [NAME ...]
       tk skills list
       tk skills info NAME
       tk skills update [NAME ...]
       tk skills remove NAME ...
       tk update
       tk doctor | whoami
       tk config show|validate|edit
       tk sessions list|export|remove|prune
       tk usage [--period today|week|month|all] [--all-projects] [--json]
       tk completion bash|zsh|fish
       tk --no-color
       tk --version

-r, --resume, -c, --continue  continue the last session in this directory
--session ID  continue an exact saved session in this directory
-p, --print   read optional stdin, print the answer and exit
--skill       add an available skill to this conversation
Chat: / commands · Tab complete · Ctrl+P models · Esc cancel
Bash and MCP run without confirmation or sandbox`

type appPaths struct{ home, project, config, cache string }

func localPaths() (appPaths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return appPaths{}, err
	}

	cwd, err := os.Getwd()
	if err != nil {
		return appPaths{}, err
	}

	cache, _ := os.UserCacheDir()

	return appPaths{home: home, project: cwd, config: filepath.Join(home, ".config", "toki"), cache: cache}, nil
}

func Run(ctx context.Context, args []string, version string, in *os.File, out, log io.Writer) error {
	paths, err := localPaths()
	if err != nil {
		return err
	}

	return paths.run(ctx, args, version, in, out, log)
}

func (paths appPaths) conversation(ctx context.Context, opts options, args []string, version string, in *os.File, out, log io.Writer) error {
	home, cwd, root := paths.home, paths.project, paths.config
	print, resume := opts.print, opts.resume
	alias, sessionID, names := opts.alias, opts.sessionID, opts.names

	if len(args) > 1 {
		return errors.New("expected one prompt; quote prompts with spaces")
	}

	if opts.sessionSet && sessionID == "" {
		return errors.New("missing session ID")
	}

	customConfig := opts.config

	cfg, err := paths.readConfig(paths.configPath(customConfig))
	if err != nil {
		return err
	}

	cfg.noColor = opts.noColor || os.Getenv("NO_COLOR") != ""
	workspace := skills.Discover(filepath.Join(root, "skills"), home, cwd)

	info, err := in.Stat()
	if err != nil {
		return err
	}

	terminal := info.Mode()&os.ModeCharDevice != 0
	if !print && !terminal {
		return errors.New(usage)
	}

	input := ""
	if len(args) > 0 {
		input = args[0]
	}

	if print && !terminal {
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

	if sessionID != "" && resume {
		return errors.New("choose --session ID or --resume, not both")
	}

	session, err := agent.OpenSessionAt(home, cwd, resume)
	if err == nil && sessionID != "" {
		session, err = session.OpenSaved(sessionID)
		resume = true
	}

	if err != nil {
		return err
	}

	defer session.Close()

	if alias == "" {
		alias = session.Alias
	}

	cfg.servers, err = mcp.Load(root)
	if err != nil {
		return err
	}

	file, tty := out.(*os.File)

	interactive := tty && !print && term.IsTerminal(in.Fd()) && term.IsTerminal(file.Fd())
	onExit := func(s *agent.Session) { printResume(log, s, customConfig) }

	if interactive {
		cfg.version = version
		cfg.loadCatalogs()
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

		return runChat(ctx, in, file, session, cfg, agent.Model{}, "", input, workspace, names, onExit)
	}

	model, alias, err := cfg.selectModel(alias)
	if err != nil {
		return err
	}

	if interactive {
		return runChat(ctx, in, file, session, cfg, model, alias, input, workspace, names, onExit)
	}

	instructions, err := workspace.Startup(names)
	if err != nil {
		return err
	}

	emit := func(event agent.ToolEvent) {
		if event.Compacted != nil {
			fmt.Fprintln(log, compactionLabel(*event.Compacted))
		} else if event.Name == "bash" {
			fmt.Fprintf(log, "$ %q\n", event.Command)
		} else {
			fmt.Fprintf(log, "MCP %s\n", event.Name)
		}
	}

	a, err := session.Start(model, alias, emit, instructions)
	if err != nil {
		return err
	}

	cfg.configureAgent(a)

	if !print {
		defer printResume(log, session, customConfig)
	}

	if resume && !print {
		question, answer := session.Last()
		fmt.Fprintf(log, "Resumed · %s\n❯ %s\n%s\n", alias, strings.Map(clean, question), strings.Map(clean, answer))
	}

	scanner := bufio.NewScanner(in)
	scanner.Buffer(nil, 1<<20)

	for {
		if input != "" {
			answer, err := a.Turn(ctx, input)
			if err != nil {
				return err
			}

			if _, err := fmt.Fprintln(out, strings.Map(clean, answer)); err != nil {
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

		if strings.HasPrefix(strings.TrimSpace(input), "/") {
			fmt.Fprintln(log, "Slash commands require an interactive terminal. /exit quits.")

			input = ""
		}
	}
}

func clean(r rune) rune {
	if unicode.IsControl(r) && r != '\n' && r != '\t' {
		return -1
	}

	return r
}

func manage(ctx context.Context, workspace skills.Workspace, args []string, out io.Writer) error {
	dir := workspace.Root

	var (
		names []string
		err   error
	)

	switch {
	case len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "-h"):
		fmt.Fprintln(out, "Toki (Токи) — coding agent\n\n"+usage)
		return nil
	case len(args) == 2 && args[0] == "info":
		meta, err := workspace.SkillInfo(args[1])
		if err != nil {
			return err
		}

		fmt.Fprintf(out, "source: %s\n", meta.Source)

		if meta.Commit != "" {
			fmt.Fprintf(out, "commit: %s\n", meta.Commit)
		}

		return nil
	case len(args) > 0 && args[0] == "update":
		names, err = (skills.Installer{}).Update(ctx, dir, args[1:])
	case len(args) > 1 && args[0] == "remove":
		names, err = skills.Remove(dir, args[1:])
	case len(args) == 1 && args[0] == "list":
		names, err = workspace.Available()
	case len(args) >= 2 && args[0] == "install":
		names, err = (skills.Installer{}).Install(ctx, dir, args[1], args[2:])
	default:
		return errors.New(usage)
	}

	for _, name := range names {
		fmt.Fprintln(out, name)
	}

	return err
}

//go:embed config.example.yaml
var exampleConfig []byte

func createConfig(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	_, err = f.Write(exampleConfig)

	return errors.Join(err, f.Close())
}

func (cfg configFile) configureAgent(a *agent.Agent) {
	a.SetServers(cfg.servers)
	a.SetBashEnv(cfg.Bash)
	a.SetCachePolicy(cfg.Cache)
	cfg.configureContext(a)
}

type configFile struct {
	noColor bool
	paths   appPaths
	Context agent.ContextPolicy `yaml:"context"`
	UI      struct {
		Mouse               *bool `yaml:"mouse"`
		ShowBash            bool  `yaml:"show_bash"`
		Welcome             *bool `yaml:"welcome"`
		SubscriptionRefresh *bool `yaml:"subscription_refresh"`
	} `yaml:"ui"`
	Update struct {
		Automatic *bool `yaml:"automatic"`
	} `yaml:"update"`
	version   string
	Cache     agent.CachePolicy `yaml:"cache"`
	Bash      agent.BashEnv     `yaml:"bash"`
	servers   mcp.Servers
	Providers map[string]provider    `yaml:"providers"`
	Aliases   map[string]string      `yaml:"aliases"`
	Default   string                 `yaml:"default"`
	Effort    map[string]string      `yaml:"effort"`
	Models    map[string]agent.Model `yaml:"models"`
	path      string
}

func readConfig(config string) (configFile, error) {
	paths, err := localPaths()
	if err != nil {
		return configFile{}, err
	}

	return paths.readConfig(config)
}

func (paths appPaths) readConfig(config string) (configFile, error) {
	cfg := configFile{path: config, paths: paths}

	data, err := os.ReadFile(config)
	if errors.Is(err, os.ErrNotExist) {
		if err := createConfig(config); err != nil {
			return cfg, err
		}

		return cfg, fmt.Errorf("created %s; check the endpoint, replace YOUR_MODEL_ID and set the API key environment variable before retrying", config)
	}

	if err != nil {
		return cfg, err
	}

	return cfg.decode(config, data)
}

func (cfg configFile) decode(config string, data []byte) (configFile, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return cfg, fmt.Errorf("%s: expected one YAML document", config)
	}

	if err := cfg.Context.Validate(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := cfg.Cache.Validate(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := cfg.Bash.Validate(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := cfg.prepare(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	cfg.loadDefaultModel()

	return cfg, nil
}

func (cfg configFile) selectModel(alias string) (agent.Model, string, error) {
	if alias == "" {
		alias = cfg.Default
	}

	model, ok := cfg.Models[alias]
	if !ok && strings.Contains(alias, "/") {
		var err error

		model, err = cfg.resolve(alias)
		if err != nil {
			return agent.Model{}, "", err
		}

		cfg.Models[alias] = model
	}

	if model.ID == "YOUR_MODEL_ID" {
		return agent.Model{}, "", fmt.Errorf("replace YOUR_MODEL_ID in %s before retrying", cfg.path)
	}

	if model.ID == "" {
		return agent.Model{}, "", fmt.Errorf("unknown model: %q", alias)
	}

	model.Reasoning = cfg.modelEffort(alias, model)

	return cfg.priceModel(model), alias, nil
}

func (cfg configFile) modelEffort(alias string, model agent.Model) string {
	if effort, ok := cfg.Effort[alias]; ok {
		return effort
	}

	return model.Reasoning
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

	command := quote(bin) + " --session " + s.ID()
	if config != "" {
		command += " --config " + quote(config)
	}

	fmt.Fprintf(w, "Chat saved. To continue, run:\n%s\n", command)
}

func (cfg configFile) configureContext(a *agent.Agent) {
	model := cfg.Models[a.Session().Alias]
	policy := cfg.contextPolicy(model)
	a.SetContextPolicy(policy)
}

func (cfg configFile) contextPolicy(model agent.Model) agent.ContextPolicy {
	policy := cfg.Context

	policy.Window = model.ContextWindow
	if policy.Window == 0 {
		policy.Window, _ = referenceWindow(model)
	}

	if p := referencePrices(model); p != nil && p.Long != nil {
		policy.StandardLimit = p.Above
		if !policy.AllowsExtended() && (policy.Window == 0 || policy.Window > p.Above) {
			policy.Window = p.Above
		}
	}

	return policy
}

func compactionLabel(event agent.Compaction) string {
	if event.Before == event.After {
		return "Reasoning archived · token savings unknown"
	}

	return fmt.Sprintf("Context compacted · ~%s → ~%s · %d items archived", tokenCount(event.Before), tokenCount(event.After), event.Items)
}

func (paths appPaths) configPath(config string) string {
	root := paths.config
	if config == "" {
		config = filepath.Join(root, "config.yaml")
		if _, err := os.Stat(config); errors.Is(err, os.ErrNotExist) {
			legacy := filepath.Join(root, "config.json")
			if _, err := os.Stat(legacy); err == nil {
				config = legacy
			}
		}
	}

	return config
}
