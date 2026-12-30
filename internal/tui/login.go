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
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
)

type (
	loginResult        string
	credentialsChanged struct {
		provider, notice string
		login            bool
	}
)

// Release the chat terminal before reading a secret. The editor, session,
// command history and model never receive the login input or callback URL.
func (c *chat) login(name, arg string) tea.Cmd {
	if arg == "" {
		c.setInput(name + " ")

		if len(c.menu) == 0 {
			c.restoreDraft()
			c.add("No login providers configured")
		}

		return nil
	}

	c.restoreDraft()

	p, ok := c.cfg.Providers[arg]
	if !ok || p.Auth == "none" {
		c.add("! Select a provider from " + name)
		return nil
	}

	if name == "/login" && os.Getenv(p.KeyEnv) != "" {
		c.add(p.KeyEnv + " already set · unset it before saving a key")
		return nil
	}

	bin, err := os.Executable()
	if err != nil {
		c.add("! " + err.Error())
		return nil
	}

	action := strings.TrimPrefix(name, "/")
	cmd := exec.CommandContext(c.ctx, bin, "--config", c.cfg.Path, action, arg)

	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		if err != nil {
			return loginResult("! " + action + " failed · try tk " + action + " " + arg + " for details")
		}

		if name == "/logout" {
			note := "Removed local credential · " + arg
			if os.Getenv(p.KeyEnv) != "" {
				note += " · " + p.KeyEnv + " still set"
			}

			return credentialsChanged{provider: arg, notice: note}
		}

		note := "API key saved locally · " + arg
		if p.Profile(arg).ChatGPT {
			note = "Signed in with ChatGPT"
		}

		return credentialsChanged{provider: arg, notice: note, login: true}
	})
}

func (c *chat) credentialsChanged(change credentialsChanged) {
	name := change.provider
	if c.cfg.Models[c.agent.Session().Alias].Provider == name {
		c.agent.ClearLimits()
		c.codexLimits = agent.Limits{}
		c.stopLimits()
	}

	p := c.cfg.Providers[name]
	for alias, m := range c.cfg.Models {
		if _, configured := p.Models[m.ID]; !configured && alias == name+"/"+m.ID && alias != c.agent.Session().Alias {
			delete(c.cfg.Models, alias)
		}
	}

	c.cfg.LoadCatalogs()
	c.add(change.notice)

	if !change.login {
		return
	}

	for _, m := range c.cfg.Models {
		if m.Provider == name && m.ID != "YOUR_MODEL_ID" {
			if !c.agent.Session().HasTurns() && len(c.startupSkills) == 0 && c.editor.Value() == "" {
				c.setInput("/model " + name + "/")
			} else {
				c.add(c.modelShortcut() + " · choose a provider or model")
			}

			return
		}
	}

	c.add("No catalog · tk models " + name + " or /model " + name + "/MODEL_ID")
}
