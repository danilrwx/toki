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
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"

	"github.com/danilrwx/toki/internal/agent"
)

func (p provider) loginLabel(name string) string {
	prefix := ""
	if status := p.status(name); status != "" {
		prefix = "● " + status + " · "
	}

	if p.Auth == "chatgpt" {
		return prefix + "OpenAI · Sign in with ChatGPT"
	}

	return prefix + "API key · " + p.BaseURL
}

func (cfg configFile) login(ctx context.Context, args []string, in *os.File, out io.Writer) error {
	if len(args) == 1 {
		for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
			p := cfg.Providers[name]
			if p.Auth != "none" {
				fmt.Fprintf(out, "tk %s %s\t%s\n", args[0], name, p.loginLabel(name))
			}
		}

		return nil
	}

	if len(args) != 2 {
		return errors.New("usage: tk login|logout PROVIDER (never pass a key as an argument)")
	}

	name := args[1]

	p, ok := cfg.Providers[name]
	if !ok || p.Auth == "none" {
		return errors.New("select a provider from tk login")
	}

	profile := p.profile(name)
	if args[0] == "logout" {
		if err := profile.Logout(); err != nil {
			return err
		}

		fmt.Fprintln(out, "Removed local credential for", name)

		if os.Getenv(p.KeyEnv) != "" {
			fmt.Fprintln(out, p.KeyEnv, "is still set")
		}

		return nil
	}

	if profile.ChatGPT {
		profile.OpenURL = terminalBrowser(out)
		if err := profile.Login(ctx, out); err != nil {
			return err
		}

		fmt.Fprintf(out, "Signed in with ChatGPT. List models: tk models %s\n", name)

		return nil
	}

	if os.Getenv(p.KeyEnv) != "" {
		return fmt.Errorf("%s is already set; unset it before saving a key", p.KeyEnv)
	}

	if !term.IsTerminal(in.Fd()) {
		return errors.New("login requires a terminal for hidden input")
	}

	if p.Discovery {
		fmt.Fprintln(out, "After saving, Toki will request this provider’s /models catalog.")
	}

	fmt.Fprintf(out, "%s · %s\nAPI key (hidden): ", name, p.BaseURL)

	data, err := term.ReadPassword(in.Fd())

	fmt.Fprintln(out)

	if err != nil {
		return err
	}

	key := strings.TrimSpace(string(data))
	clear(data)

	if key == "" || strings.IndexFunc(key, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) != -1 {
		return errors.New("invalid API key")
	}

	if err := profile.SaveKey(key); err != nil {
		return err
	}

	fmt.Fprintln(out, "Saved API key locally for", name)

	if p.Discovery {
		if _, err := p.listModels(ctx, name, true, out); err != nil {
			fmt.Fprintln(out, "Catalog unavailable:", err)
		}
	}

	return nil
}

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
	cmd := exec.CommandContext(c.ctx, bin, "--config", c.cfg.path, action, arg)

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
		if p.Auth == "chatgpt" {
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

	c.cfg.loadCatalogs()
	c.add(change.notice)

	if !change.login {
		return
	}

	for _, m := range c.cfg.Models {
		if m.Provider == name && m.ID != "YOUR_MODEL_ID" {
			if !c.agent.Session().HasTurns() && len(c.startupSkills) == 0 && c.editor.Value() == "" {
				c.setInput("/model " + name + "/")
			} else {
				c.add("Ctrl+P · switching providers starts a new chat")
			}

			return
		}
	}

	c.add("No catalog · tk models " + name + " or /model " + name + "/MODEL_ID")
}

func terminalBrowser(out io.Writer) func(context.Context, string) {
	if file, ok := out.(*os.File); ok && term.IsTerminal(file.Fd()) {
		return openBrowser
	}

	return nil
}

// Pass one URL argument, never a shell command. In a Box session xdg-open
// also forwards the loopback redirect_uri to the browser on the host.
func openBrowser(ctx context.Context, link string) {
	opener := os.Getenv("BROWSER")
	if opener == "0" {
		return
	}

	if opener == "" {
		opener = "xdg-open"
		if runtime.GOOS == "darwin" {
			opener = "open"
		}
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	_ = exec.CommandContext(ctx, opener, link).Run()
}
