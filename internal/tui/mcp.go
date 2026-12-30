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

package tui

import (
	"context"
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/terminal"
)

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

	s, ok := c.cfg.Servers[name]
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
		ctx, servers := c.ctx, c.cfg.Servers.InDirectory(c.agent.Session().WorkingDirectory())

		return func() tea.Msg {
			var b strings.Builder
			if err := terminal.ListTools(ctx, servers, name, &b); err != nil {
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

func (l *mcpLogin) Run() error            { return l.server.Login(l.ctx, l.name, l.out, terminal.Browser(l.out)) }
func (*mcpLogin) SetStdin(io.Reader)      {}
func (*mcpLogin) SetStderr(io.Writer)     {}
func (l *mcpLogin) SetStdout(w io.Writer) { l.out = w }
