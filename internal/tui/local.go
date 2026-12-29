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
	"crypto/sha256"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
)

type shellResult struct {
	command, output string
	private         bool
	err             error
}

// Only explicit Enter in an idle editor can start a local command. In
// particular, never turn queued, resumed or command-line prompts into code.
func (c *chat) localBash(value string) tea.Cmd {
	if c.cancel != nil || len(c.images) > 0 || c.editIndex != 0 || c.queueDraft != nil {
		c.add("! Bash needs an idle prompt without attachments")
		return nil
	}

	private := strings.HasPrefix(value, "!!")

	command := strings.TrimPrefix(value, "!")
	if private {
		command = strings.TrimPrefix(command, "!")
	}

	if strings.TrimSpace(command) == "" {
		c.add("! Type a Bash command after ! or !!")
		return nil
	}

	if !private && c.agent.Session().Alias == "" {
		c.add("! Choose a model first or use !! for local output")
		return nil
	}

	if strings.ContainsAny(command, "\n\r") || len(c.pastes) > 0 || c.pastedShell {
		if !c.confirm(value, "Pasted or multiline Bash · press Enter again to execute locally") {
			return nil
		}
	}

	c.pastes = nil
	c.pastedShell = false
	c.setInput("")
	c.view.GotoBottom()
	a := c.agent

	r := &shellResult{command: command, private: private}
	cmd := c.begin(runningShell, func(ctx context.Context) tea.Msg {
		r.output, r.err = a.RunLocal(ctx, command, private)
		return r
	})
	c.shell = r

	return cmd
}

func (c *chat) canSendDuringShell(value string) bool {
	return c.shell != nil && !c.shell.private && !c.stopping && c.cfg.UI.BackgroundOnSteer && c.tasks != nil &&
		!IsSlashCommand(strings.TrimSpace(value)) && !strings.HasPrefix(value, "!")
}

func (c *chat) finishShell(r shellResult) {
	c.finish()

	if c.stopping || r.err != nil {
		c.add("! Bash stopped · command may already have run")
		return
	}

	if !r.private && (agent.PossibleSecret(r.command) || agent.PossibleSecret(r.output)) {
		c.add("! Possible secret · Bash output kept out of context and hidden")
		return
	}

	if r.private {
		c.message("·", "Local only · "+r.output)
		return
	}

	if err := c.agent.IncludeLocal(r.command, r.output); err != nil {
		c.add("! Bash ran · " + err.Error())
		return
	}

	c.history = append(c.history, agent.Input{Text: "!" + r.command})
	c.pos = len(c.history)
	c.message("·", "Bash · added to context\n"+r.output)
}

func (c *chat) confirm(text, warning string) bool {
	sum := sha256.Sum256([]byte(text))
	if c.confirmation == sum {
		c.confirmation = [32]byte{}
		return true
	}

	c.confirmation = sum
	c.add("! " + warning)
	c.view.GotoBottom()

	return false
}

func (c *chat) warnSecret(text, action string) bool {
	return agent.PossibleSecret(text) && !c.confirm(action+"\x00"+text, "Possible secret · edit it or repeat the shortcut to send anyway")
}
