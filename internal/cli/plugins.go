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
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/skills"
)

func plugins(ctx context.Context, root string, args []string, out io.Writer) error {
	dir := filepath.Join(root, "plugins")

	if len(args) == 0 || args[0] == "--help" {
		fmt.Fprintln(out, usage)
		return nil
	}

	switch args[0] {
	case "install":
		if len(args) != 2 && len(args) != 3 {
			return errors.New("usage: tk plugins install REPO [NAME]")
		}

		name := ""
		if len(args) == 3 {
			name = args[2]
		}

		name, err := (skills.Installer{}).InstallPlugin(ctx, dir, args[1], name, false, mcp.StagePlugin)
		if err != nil {
			return err
		}

		return pluginSummary(dir, name, out)
	case "list", "update":
		names := args[1:]
		if len(names) == 0 {
			var err error

			names, err = skills.Plugins(dir)
			if err != nil {
				return err
			}
		}

		for _, name := range names {
			if args[0] == "update" {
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
		if len(args) == 2 {
			_, err := skills.Remove(dir, args[1:])
			return err
		}
	}

	return errors.New(usage)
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

func mcpCommand(ctx context.Context, root string, args []string, out io.Writer) error {
	servers, err := mcp.Load(root)
	if err != nil {
		return err
	}

	if len(args) == 0 || len(args) == 1 && args[0] == "list" {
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

	if len(args) != 2 {
		return errors.New("usage: tk mcp list | tk mcp tools|login|logout SERVER")
	}

	name := args[1]

	s, ok := servers[name]
	if !ok {
		return fmt.Errorf("unknown MCP server: %q", name)
	}

	switch args[0] {
	case "tools":
		return listTools(ctx, servers, name, out)
	case "login":
		if err := s.Login(ctx, name, out, terminalBrowser(out)); err != nil {
			return err
		}

		fmt.Fprintln(out, "Signed in to MCP", name)

		return nil
	case "logout":
		return s.Logout(name)
	}

	return errors.New(usage)
}

func (c *chat) mcpMenu(arg string) tea.Cmd {
	if arg == "" {
		c.setInput("/mcp ")

		if len(c.menu) == 0 {
			c.restoreDraft()
			c.add("No servers · configure ~/.config/toki/mcp.yaml or install a plugin")
		}

		return nil
	}

	c.restoreDraft()

	action, name, _ := strings.Cut(arg, " ")

	s, ok := c.cfg.servers[name]
	if !ok {
		c.add("! Unknown MCP server")
		return nil
	}

	if action == "logout" {
		if err := s.Logout(name); err != nil {
			c.add("! " + err.Error())
		} else {
			c.add("MCP signed out · " + name)
		}

		return nil
	}

	if action == "tools" {
		ctx, servers := c.ctx, c.cfg.servers

		return func() tea.Msg {
			var b strings.Builder
			if err := listTools(ctx, servers, name, &b); err != nil {
				return loginResult("! " + err.Error())
			}

			return loginResult("MCP · " + name + "\n" + strings.TrimSpace(b.String()))
		}
	}

	if action != "login" {
		c.add("! Use /mcp login SERVER or /mcp logout SERVER")
		return nil
	}

	login := &mcpLogin{ctx: c.ctx, server: s, name: name}

	return tea.Exec(login, func(err error) tea.Msg {
		if err != nil {
			return loginResult("! MCP " + name + " · " + err.Error())
		}

		return loginResult("MCP signed in · " + name)
	})
}

// Release the terminal for browser sign-in, but keep the precise login error
// when Bubble Tea restores the alternate screen.
type mcpLogin struct {
	ctx    context.Context
	server mcp.Server
	name   string
	out    io.Writer
}

func (l *mcpLogin) Run() error            { return l.server.Login(l.ctx, l.name, l.out, terminalBrowser(l.out)) }
func (*mcpLogin) SetStdin(io.Reader)      {}
func (*mcpLogin) SetStderr(io.Writer)     {}
func (l *mcpLogin) SetStdout(w io.Writer) { l.out = w }

func listTools(ctx context.Context, servers mcp.Servers, name string, out io.Writer) error {
	hub := mcp.New(servers)
	defer hub.Close()

	tools, err := hub.Names(ctx, name)
	if err != nil {
		return err
	}

	for _, tool := range tools {
		fmt.Fprintln(out, strings.Map(clean, tool))
	}

	return nil
}
