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
	"strings"

	"github.com/danilrwx/toki/internal/agent"
)

func (c *chat) saveDraft() error {
	if c.cancel != nil || c.editIndex != 0 || c.agent.Session().Alias == "" {
		return nil
	}

	if err := c.persistDrafts(c.unsentInputs()); err != nil {
		return err
	}

	c.draftDirty = false

	return nil
}

func safeDrafts(inputs []agent.Input) []agent.Input {
	var safe []agent.Input

	for _, in := range inputs {
		in = messageDraft(in)
		if (in.Text != "" || len(in.Images) > 0) && !agent.PossibleSecret(in.Text) {
			safe = append(safe, in)
		}
	}

	return safe
}

func (c *chat) persistDrafts(inputs []agent.Input) error {
	safe := safeDrafts(inputs)
	if len(safe) == 0 {
		return c.agent.Session().SaveDraft(agent.Input{})
	}

	return c.agent.Session().SaveDraft(safe[0], safe[1:]...)
}

func (c *chat) recoverDraft() {
	input, rest, err := c.agent.Session().LoadDrafts()
	if err != nil {
		c.add("! " + err.Error())
		return
	}

	if input.Text != "" || len(input.Images) > 0 {
		c.setDraft(input)
		c.recovered = rest
		c.showRemaining()
		c.add("Draft restored · not sent")
	}
}

// A picker temporarily replaces the editor, not the user's draft. A queue
// edit instead owns a second unsent input until the edit is submitted.
func (c *composer) unsentInputs() []agent.Input {
	var input agent.Input
	if c.draft != nil {
		input = *c.draft
	} else if c.picker == "" {
		input = c.currentInput()
	}
	// Filter each editor separately: a command appended to an ordinary message
	// would no longer have its command prefix at the start of the draft.
	inputs := []agent.Input{messageDraft(input)}
	if c.queueDraft != nil {
		inputs = append(inputs, messageDraft(*c.queueDraft))
	}

	return append(recoveryDrafts(inputs), c.recovered...)
}

// Keep the familiar combined draft when it fits. On overflow preserve the
// original message boundaries so each screenshot stays with its question.
func recoveryDrafts(inputs []agent.Input) []agent.Input {
	var drafts []agent.Input

	count := 0

	for _, in := range inputs {
		if in.Text != "" || len(in.Images) > 0 {
			drafts = append(drafts, in)
			count += len(in.Images)
		}
	}

	if count <= maxImages && len(drafts) > 1 {
		return []agent.Input{joinInputs(drafts...)}
	}

	return drafts
}

func (c *chat) showRemaining() {
	if len(c.recovered) > 0 {
		c.add("More drafts to review · not queued")
	}
}

func messageDraft(input agent.Input) agent.Input {
	if strings.HasPrefix(strings.TrimSpace(input.Text), "/") || strings.HasPrefix(input.Text, "!") {
		return agent.Input{}
	}

	return input
}

func joinInputs(inputs ...agent.Input) agent.Input {
	var texts, images []string

	for _, in := range inputs {
		if in.Text != "" {
			texts = append(texts, in.Text)
		}

		images = append(images, in.Images...)
	}

	return agent.Input{Text: strings.Join(texts, "\n"), Images: images}
}
