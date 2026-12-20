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
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	command "github.com/urfave/cli/v3"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/skills"
)

const completionFlag = "--generate-shell-completion"

func configureCompletion(c *command.Command) {
	c.Hidden = false
	c.ShellComplete = completeNames
	c.Usage = "Generate shell completion"
	c.Description = ""

	c.Commands = slices.DeleteFunc(c.Commands, func(child *command.Command) bool { return child.Name == "pwsh" })
	for _, child := range c.Commands {
		child.ShellComplete = completeNames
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
	// Fail closed if a dependency update changes any expected template fragment.
	valid := true
	replace := func(old, new string) {
		if strings.Count(script, old) != 1 {
			valid = false
			return
		}

		script = strings.Replace(script, old, new, 1)
	}

	switch shell {
	case "bash":
		replace(`__tk_init_completion -n "=:" || return`, `local prefix="" last="${words[cword-1]}"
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
    fi`)
		replace(`request_comp="$(__tk_build_completion_request)"`+"\n"+`    opts=$(eval "${request_comp}" 2>/dev/null)`, `opts=$(command tk "${words[@]:1:cword-1}" --generate-shell-completion 2>/dev/null)`)
		replace(`if [[ "${line}" == *:* ]]; then
        token="${line%%:*}"
        description="${line#*:}"
      fi`, `if [[ -n "$prefix" ]]; then
        [[ $line == "$prefix"* ]] || continue
        token=${line#"$prefix"}
      fi`)
	case "zsh":
		replace(`local current`, `local current
 local -a words=("${words[@]:0:$CURRENT}")`)
		replace(`"-"*`, `--*=*`)
		replace(`_describe 'values' opts`, `compadd -a opts`)
	case "fish":
		replace(`"-*"`, `"--*=*"`)
		replace(`string split -m 1 ":"`, `string split -m 1 \t`)
		replace("complete -c tk -f -a", "complete -c tk -a")
	}

	if !valid || strings.Contains(script, "eval ") || strings.Contains(script, `token="${line%%:*}"`) || !strings.Contains(script, completionFlag) {
		return errors.New("unsupported completion template")
	}

	_, err := io.WriteString(out, script)

	return err
}

var safeWord = regexp.MustCompile(`^[-a-zA-Z0-9_./:+@]+$`)

func (paths appPaths) complete(ctx context.Context, root *command.Command, words []string, prefix string) error {
	if slices.Contains(words, "--") {
		return nil
	}

	var attach, value string

	if name, part, ok := strings.Cut(prefix, "="); ok && strings.HasPrefix(name, "--") {
		if !safeWord.MatchString(name) {
			return nil
		}

		value, attach, prefix = name, name+"=", part
	} else if n := len(words); n > 0 {
		name, ok := strings.CutPrefix(words[n-1], "--")
		if flag, found := rootFlag(root, name).(command.DocGenerationFlag); ok && found && flag.TakesValue() {
			value, words = words[n-1], words[:n-1]
		}
	}

	if value == "--config" {
		return nil
	}

	service := serviceMode(words, root)
	if !service {
		root.Commands = nil
	}

	// urfave's default reads os.Args and emits name:description. Use its
	// parsed command tree, but keep qualified names such as demo:fix intact.
	root.EnableShellCompletion = true

	root.ConfigureShellCompletionCommand = func(c *command.Command) {
		configureCompletion(c)
		c.Hidden = !service
	}
	if value != "" {
		root.ShellComplete = func(_ context.Context, c *command.Command) {
			if c.Bool("version") || c.Args().Present() {
				return
			}

			switch value {
			case "--session":
				emit(c, paths.sessionIDs())
			case "--skill":
				emit(c, paths.availableSkills())
			case "--model":
				cfg := paths.completionConfig(c.String("config"))
				cfg.LoadCatalogs()
				cfg.IncludePresets()
				emit(c, slices.Collect(maps.Keys(cfg.Models)))
			}
		}
	}
	// Only --flag=value and the legacy --words protocol carry a partial word.
	argv := append(append([]string{"tk"}, words...), completionFlag)
	if prefix == "" && attach == "" {
		return root.Run(ctx, argv)
	}

	out := root.Writer

	var matches strings.Builder

	root.Writer = &matches
	if err := root.Run(ctx, argv); err != nil {
		return err
	}

	for word := range strings.Lines(matches.String()) {
		word = strings.TrimSuffix(word, "\n")
		if strings.HasPrefix(word, prefix) && safeWord.MatchString(word) {
			fmt.Fprintln(out, attach+word)
		}
	}

	return nil
}

func emit(c *command.Command, names []string) {
	slices.Sort(names)

	for _, name := range slices.Compact(names) {
		if safeWord.MatchString(name) {
			fmt.Fprintln(c.Root().Writer, name)
		}
	}
}

func completeNames(_ context.Context, c *command.Command) {
	if c == c.Root() && c.Bool("version") {
		return
	}

	suggest(c, nil)
}

func suggest(c *command.Command, names []string) {
	if !c.Args().Present() {
		for _, f := range append(c.VisibleFlags(), c.VisiblePersistentFlags()...) {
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

	emit(c, names)
}

func (paths appPaths) completeProviders(_ context.Context, c *command.Command) {
	cfg := paths.completionConfig(c.String("config"))
	if c.Args().Present() {
		if c.Name == "models" && c.NArg() == 1 && cfg.Providers[c.Args().First()].Discovery {
			emit(c, []string{"--refresh"})
		}

		return
	}

	var names []string

	for name, p := range cfg.Providers {
		if c.Name == "models" || p.Auth != "none" {
			names = append(names, name)
		}
	}

	suggest(c, names)
}

func (paths appPaths) completeSessions(_ context.Context, c *command.Command) {
	if !c.Args().Present() {
		suggest(c, paths.sessionIDs())
	}
}

func (paths appPaths) completeServers(_ context.Context, c *command.Command) {
	if !c.Args().Present() {
		servers, _ := mcp.Load(paths.Config)
		suggest(c, slices.Collect(maps.Keys(servers)))
	}
}

func (paths appPaths) completePlugins(_ context.Context, c *command.Command) {
	if c.Name == "remove" && c.Args().Present() {
		return
	}

	names, _ := skills.Plugins(filepath.Join(paths.Config, "plugins"))
	suggest(c, names)
}

func (paths appPaths) availableSkills() []string {
	names, _ := skills.Discover(filepath.Join(paths.Config, "skills"), paths.Home, paths.Project).Available()
	return names
}

func (paths appPaths) completeSkills(_ context.Context, c *command.Command) {
	if c.Name == "info" {
		if !c.Args().Present() {
			suggest(c, paths.availableSkills())
		}

		return
	}

	names, _ := skills.List(filepath.Join(paths.Config, "skills"))
	suggest(c, names)
}

func (paths appPaths) completionConfig(file string) config.File {
	path := paths.ConfigPath(file)
	if loaded, err := paths.Inspect(path); err == nil {
		return loaded
	}

	cfg := config.File{Paths: paths.Paths, Path: path}
	_ = cfg.Prepare()

	return cfg
}

func (paths appPaths) sessionIDs() []string {
	s, err := agent.OpenSessionAt(paths.Home, paths.Project, false)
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
