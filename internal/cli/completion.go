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
	_ "embed"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/skills"
)

//go:embed completion.bash
var bashCompletion string

//go:embed completion.zsh
var zshCompletion string

//go:embed completion.fish
var fishCompletion string

// A completion is not an invocation. Never run a command, create a config,
// refresh OAuth, open a session for writing or contact a provider on Tab.
func (paths appPaths) completion(args []string, out io.Writer) error {
	if len(args) == 1 {
		var script string

		switch args[0] {
		case "bash":
			script = bashCompletion
		case "zsh":
			script = zshCompletion
		case "fish":
			script = fishCompletion
		}

		if script != "" {
			_, err := io.WriteString(out, script)
			return err
		}
	}

	if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, "usage: tk completion bash|zsh|fish")
		return nil
	}

	if len(args) < 2 || args[0] != "--words" {
		return errors.New("usage: tk completion bash|zsh|fish")
	}

	prefix := args[len(args)-1]
	matches := paths.candidates(args[1 : len(args)-1])
	slices.Sort(matches)

	for _, word := range slices.Compact(matches) {
		if strings.HasPrefix(word, prefix) && safeWord.MatchString(word) {
			fmt.Fprintln(out, word)
		}
	}

	return nil
}

var safeWord = regexp.MustCompile(`^[-a-zA-Z0-9_./:+@]+$`)

func (paths appPaths) candidates(words []string) []string {
	skillsRoot := filepath.Join(paths.config, "skills")
	available := func() []string {
		names, _ := skills.Discover(skillsRoot, paths.home, paths.project).Available()
		return names
	}

	var value string
	if len(words) > 0 && slices.Contains([]string{"--skill", "--session", "--model", "--config"}, words[len(words)-1]) {
		value = words[len(words)-1]
		words = words[:len(words)-1]
	}

	c, service := paths.completionState(words)
	if c == nil {
		return nil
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
		for _, node := range c.Lineage() {
			for _, f := range node.Flags {
				if visible, ok := f.(interface{ IsVisible() bool }); ok && !visible.IsVisible() {
					continue
				}

				for _, name := range f.Names() {
					prefix := "--"
					if len(name) == 1 {
						prefix = "-"
					}

					names = append(names, prefix+name)
				}
			}
		}

		for _, child := range c.Commands {
			if !child.Hidden && (c != c.Root() || service) {
				names = append(names, child.Name)
			}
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
