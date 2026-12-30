// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) submit(value string) tea.Cmd {
	if c.pasting || !c.validImages() {
		return nil
	}

	expanded := c.expand(value)
	if strings.HasPrefix(expanded, "!") {
		return c.localBash(expanded)
	}

	if c.mention != "" && len(c.menu) > 0 {
		c.completeFile()
		return nil
	}

	if c.cancel != nil && c.stopping {
		return nil
	}

	if c.editIndex == 0 && IsSlashCommand(strings.TrimSpace(value)) {
		return c.submitCommand(value)
	}

	if c.agent.Session().Alias == "" {
		c.add("Choose a model with " + c.modelShortcut() + " or /login first")
		return nil
	}

	if len(c.images) > 0 && strings.TrimSpace(value) == "" {
		value = imagePrompt
		expanded = value
	}

	display := value

	value = expanded
	if strings.TrimSpace(value) == "" || c.warnSecret(value, "enter") {
		return nil
	}

	if c.operation == runningShell {
		if c.tasks.Detach() == 0 {
			return c.showNotice("Draft kept · send after the operation finishes")
		}

		// Detach releases RunLocal, not the command. Record its job ID before
		// starting the turn; ignore the queued result from this worker later.
		c.join()
		c.finishShell(*c.shell)
	}

	submitted := agent.Input{Text: value, Images: c.images}
	if c.editIndex == 0 && c.cancel == nil {
		if err := c.stageSubmission(submitted); err != nil {
			c.add("! " + err.Error())
			return nil
		}
	}

	if c.editIndex != 0 {
		images := c.images
		if err := c.forkForEdit(); err != nil {
			c.add("! " + err.Error())
			return nil
		}

		c.images = images
	}

	if c.cancel != nil {
		c.pushSteering(value)

		return nil
	}

	c.setInput("")
	c.pastes = nil

	label := attachmentLine(len(c.images))

	cmd := c.send(value)
	c.submitted = &submitted
	c.afterDraftSent()

	if display != value {
		c.thread[len(c.thread)-1].text = label + strings.Map(terminal.Clean, display)
		c.reflow()
	}

	return cmd
}

func (c *chat) submitCommand(value string) tea.Cmd {
	command := strings.TrimSpace(value)
	if len(c.menu) > 0 {
		command = c.menu[c.selected].value
	}

	name, arg, _ := strings.Cut(command, " ")

	name = canonicalCommand(name)
	switch name {
	case "/paste", "/queue", "/steer", "/clip", "/copy", "/ibis", "/jobs", "/agents":
		return c.execute(command)
	}

	if len(c.images) > 0 {
		c.add("Send the images first or press Esc to remove them")
		return nil
	}

	if c.operation == answering && c.cancel != nil {
		switch name {
		case "/q", "/exit":
			if arg != "" {
				c.add("Unexpected argument for " + name)
				return nil
			}

			c.restoreDraft()

			c.quitAfterTurn = !c.quitAfterTurn
			if c.quitAfterTurn {
				c.add("Will quit after this response · /q again to cancel")
			} else {
				c.add("Quit cancelled")
			}

			return nil
		case "/effort":
			if arg != "" {
				if !slices.Contains(c.efforts(), arg) {
					c.add("! Unknown effort")
					return nil
				}

				c.nextEffort = &arg
				c.restoreDraft()
				c.add("Next reasoning · " + arg)

				return nil
			}
		case "/rename":
			if strings.TrimSpace(arg) != "" {
				title := strings.TrimSpace(c.expand(arg))
				c.nextTitle = &title
				c.restoreDraft()
				c.add("Will rename after this response")

				return nil
			}
		}
	}

	if c.operation == answering && name == "/btw" && c.questions != nil {
		if c.aside != nil {
			return c.showNotice("A side question is already running")
		}

		return c.execute(command)
	}

	if c.cancel != nil && c.operation == answering && name == "/skills" && arg == "" {
		return c.execute(command)
	}

	if c.cancel != nil && (c.operation != answering || !slices.Contains([]string{"/model", "/effort", "/rename", "/status", "/usage", "/help", "/bash", "/clear", "/mouse", "/search", "/prompts", "/statusline", "/theme"}, name)) {
		c.add("Wait for the current response to finish before using " + name)
		return nil
	}

	return c.execute(command)
}
