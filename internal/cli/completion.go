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
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	command "github.com/urfave/cli/v3"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/skills"
)

const completionFlag = "--generate-shell-completion"

func configureCompletion(c *command.Command) {
	c.Hidden = false
	c.Usage = "Generate shell completion"
	c.Description = ""

	c.Commands = slices.DeleteFunc(c.Commands, func(child *command.Command) bool { return child.Name == "pwsh" })
	for _, child := range c.Commands {
		generate := child.Action
		child.Action = func(ctx context.Context, cmd *command.Command) error {
			root := cmd.Root()
			out := root.Writer

			var b strings.Builder

			root.Writer = &b
			err := generate(ctx, cmd)
			root.Writer = out

			if err != nil {
				return err
			}

			return writeCompletion(out, cmd.Name, b.String())
		}
	}
}

// Adapt the upstream templates, not the command tree. Never eval a command
// line on Tab. Toki emits plain candidates: ':' belongs to a qualified name.
func writeCompletion(out io.Writer, shell, script string) error {
	switch shell {
	case "bash":
		script = strings.Replace(script, `__tk_init_completion -n "=:" || return`, `local prefix="" last="${words[cword-1]}"
    if [[ $last == : && $cword -ge 3 ]]; then
      prefix="${words[cword-2]}:"
      ((cword-=2))
    fi
    if [[ ${words[cword-1]} == = ]]; then ((--cword)); fi
    if [[ $cur == = ]]; then cur=""; fi
    if [[ ${words[cword-1]} == --config || ${words[cword-1]} == install ]]; then
      local file
      while IFS= read -r file; do COMPREPLY+=("$file"); done < <(compgen -f -- "$cur")
      compopt -o filenames 2>/dev/null || :
      return 0
    fi`, 1)
		script = strings.Replace(script, `request_comp="$(__tk_build_completion_request)"`+"\n"+`    opts=$(eval "${request_comp}" 2>/dev/null)`, `opts=$(command tk "${words[@]:1:cword-1}" --generate-shell-completion 2>/dev/null)`, 1)
		script = strings.Replace(script, `if [[ "${line}" == *:* ]]; then
        token="${line%%:*}"
        description="${line#*:}"
      fi`, `if [[ -n "$prefix" ]]; then
        [[ $line == "$prefix"* ]] || continue
        token=${line#"$prefix"}
      fi`, 1)
	case "zsh":
		script = strings.Replace(script, `local current`, `local current
 local -a words=("${words[@]:0:$CURRENT}")`, 1)
		script = strings.Replace(script, `"-"*`, `--*=*`, 1)
		script = strings.Replace(script, `_describe 'values' opts`, `compadd -a opts`, 1)
	case "fish":
		script = strings.Replace(script, `"-*"`, `"--*=*"`, 1)
		script = strings.Replace(script, `string split -m 1 ":"`, `string split -m 1 \t`, 1)
		script = strings.Replace(script, "complete -c tk -f -a", "complete -c tk -a", 1)
	}

	if strings.Contains(script, "eval ") || strings.Contains(script, `token="${line%%:*}"`) || !strings.Contains(script, completionFlag) {
		return errors.New("unsupported completion template")
	}

	_, err := io.WriteString(out, script)

	return err
}

var safeWord = regexp.MustCompile(`^[-a-zA-Z0-9_./:+@]+$`)

func (paths appPaths) complete(ctx context.Context, root *command.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}

	prefix, words := args[len(args)-1], args[:len(args)-1]

	var attach string

	if name, part, ok := strings.Cut(prefix, "="); ok && strings.HasPrefix(name, "--") {
		words = append(slices.Clone(words), name)
		attach, prefix = name+"=", part
	}

	if slices.Contains(words, "--") {
		return nil
	}

	var value string
	if len(words) > 0 && slices.Contains([]string{"--skill", "--session", "--model", "--config"}, words[len(words)-1]) {
		value = words[len(words)-1]
		words = words[:len(words)-1]
	}

	service := serviceMode(words, root)
	if !service {
		root.Commands = nil
	}

	finish := func(_ context.Context, c *command.Command) {
		if c.Bool("version") {
			return
		}

		matches := paths.candidates(c, value)
		slices.Sort(matches)

		for _, word := range slices.Compact(matches) {
			if strings.HasPrefix(word, prefix) && safeWord.MatchString(word) {
				fmt.Fprintln(root.Writer, attach+word)
			}
		}
	}
	root.EnableShellCompletion = true

	root.ConfigureShellCompletionCommand = func(c *command.Command) {
		configureCompletion(c)
		c.Hidden = !service
		c.ShellComplete = finish
	}
	if err := root.Walk(func(c *command.Command) error { c.ShellComplete = finish; return nil }); err != nil {
		return err
	}

	return root.Run(ctx, append(append([]string{"tk"}, words...), completionFlag))
}

func (paths appPaths) candidates(c *command.Command, value string) []string {
	skillsRoot := filepath.Join(paths.config, "skills")
	available := func() []string {
		names, _ := skills.Discover(skillsRoot, paths.home, paths.project).Available()
		return names
	}

	opts := readOptions(c)
	if value != "" {
		if c != c.Root() || c.Args().Present() {
			return nil
		}

		switch value {
		case "--config":
			return nil
		case "--skill":
			return available()
		case "--session":
			return paths.sessionIDs()
		case "--model":
			cfg := paths.completionConfig(opts.config)
			cfg.loadCatalogs()

			for name, p := range cfg.Providers {
				cfg.addCatalog(name, &modelCatalog{IDs: p.starters})
			}

			return slices.Collect(maps.Keys(cfg.Models))
		}
	}

	var names []string

	if !c.Args().Present() {
		for _, f := range c.VisibleFlags() {
			for _, name := range f.Names() {
				prefix := "--"
				if len(name) == 1 {
					prefix = "-"
				}

				names = append(names, prefix+name)
			}
		}

		for _, child := range c.VisibleCommands() {
			names = append(names, child.Name)
		}
	}

	lineage := c.Lineage()
	if len(lineage) > 1 {
		parent := lineage[1]
		switch parent.Name {
		case "mcp":
			if !c.Args().Present() && c.Name != "list" {
				servers, _ := mcp.Load(paths.config)
				names = append(names, slices.Collect(maps.Keys(servers))...)
			}
		case "sessions":
			if !c.Args().Present() && slices.Contains([]string{"export", "remove"}, c.Name) {
				names = append(names, paths.sessionIDs()...)
			}
		case "plugins":
			if c.Name == "list" || c.Name == "update" || c.Name == "remove" && !c.Args().Present() {
				plugins, _ := skills.Plugins(filepath.Join(paths.config, "plugins"))
				names = append(names, plugins...)
			}
		case "skills":
			if c.Name == "info" && !c.Args().Present() {
				names = append(names, available()...)
			}

			if c.Name == "remove" || c.Name == "update" {
				installed, _ := skills.List(skillsRoot)
				names = append(names, installed...)
			}
		}
	}

	if !c.Args().Present() && slices.Contains([]string{"models", "login", "logout"}, c.Name) {
		cfg := paths.completionConfig(opts.config)
		for name, p := range cfg.Providers {
			if c.Name == "models" || p.Auth != "none" {
				names = append(names, name)
			}
		}
	}

	if c.Name == "models" && c.Args().Len() == 1 && paths.completionConfig(opts.config).Providers[c.Args().First()].Discovery {
		names = append(names, "--refresh")
	}

	return names
}

func (paths appPaths) completionConfig(config string) configFile {
	path := paths.configPath(config)

	cfg := configFile{paths: paths, path: path}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() <= catalogLimit {
		if data, err := os.ReadFile(path); err == nil {
			if loaded, err := cfg.decode(path, data); err == nil {
				return loaded
			}
		}
	}

	_ = cfg.prepare()

	return cfg
}

func (paths appPaths) sessionIDs() []string {
	s, err := agent.OpenSessionAt(paths.home, paths.project, false)
	if err != nil {
		return nil
	}

	list, _ := s.List()

	var ids []string
	for _, chat := range list {
		ids = append(ids, chat.ID)
	}

	return ids
}
