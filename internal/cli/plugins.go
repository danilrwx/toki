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
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	command "github.com/urfave/cli/v3"

	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/skills"
	"github.com/danilrwx/toki/internal/terminal"
)

func plugins(ctx context.Context, root, action string, args command.Args, out io.Writer) error {
	dir := filepath.Join(root, "plugins")

	switch action {
	case "install":
		name, err := (skills.Installer{}).InstallPlugin(ctx, dir, args.First(), args.Get(1), false, mcp.StagePlugin)
		if err != nil {
			return err
		}

		return pluginSummary(dir, name, out)
	case "list", "update":
		names := args.Slice()
		if len(names) == 0 {
			var err error

			names, err = skills.Plugins(dir)
			if err != nil {
				return err
			}
		}

		for _, name := range names {
			if action == "update" {
				if _, err := (skills.Installer{}).InstallPlugin(ctx, dir, "", name, true, mcp.StagePlugin); err != nil {
					return err
				}
			}

			if err := pluginSummary(dir, name, out); err != nil {
				return err
			}
		}

		return nil
	case "remove":
		_, err := skills.Remove(dir, args.Slice())
		return err
	}

	return fmt.Errorf("unknown plugins command %q", action)
}

func pluginSummary(dir, name string, out io.Writer) error {
	info, err := skills.Info(dir, name)
	if err != nil {
		return err
	}

	base := filepath.Join(dir, name)

	list, err := skills.List(filepath.Join(base, "skills"))
	if err != nil {
		return err
	}

	servers, _, err := mcp.Plugin(base)
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "%s\t%.12s\t%d skills\tMCP: %s\n", name, info.Commit, len(list), strings.Join(slices.Sorted(maps.Keys(servers)), ", "))

	return nil
}

func mcpCommand(ctx context.Context, cfg config.File, root, action, name string, out io.Writer) error {
	servers, err := cfg.LoadServers(root)
	if err != nil {
		return err
	}

	if action == "list" {
		for _, name := range slices.Sorted(maps.Keys(servers)) {
			s := servers[name]

			kind := "http"
			if s.Command != "" {
				kind = "stdio"
			}

			state := ""
			if s.OAuthSaved(name) {
				state = "\tOAuth saved"
			}

			fmt.Fprintf(out, "%s\t%s\t%s%s\n", name, kind, s.Source, state)
		}

		return nil
	}

	s, ok := servers[name]
	if !ok {
		return fmt.Errorf("unknown MCP server: %q", name)
	}

	switch action {
	case "tools":
		return terminal.ListTools(ctx, servers, name, out)
	case "login":
		if err := s.Login(ctx, name, out, terminal.Browser(out)); err != nil {
			return err
		}

		fmt.Fprintln(out, "Signed in to MCP", name)

		return nil
	case "logout":
		return s.Logout(name)
	}

	return fmt.Errorf("unknown MCP command %q", action)
}
