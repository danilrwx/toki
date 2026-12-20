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

	input := c.unsentInput()

	if strings.HasPrefix(input.Text, "!") || strings.HasPrefix(input.Text, "/") || agent.PossibleSecret(input.Text) {
		input = agent.Input{}
	}

	if err := c.agent.Session().SaveDraft(input); err != nil {
		return err
	}

	c.draftDirty = false

	return nil
}

func (c *chat) recoverDraft() {
	input, err := c.agent.Session().LoadDraft()
	if err != nil {
		c.add("! " + err.Error())
		return
	}

	if input.Text != "" || len(input.Images) > 0 {
		c.setDraft(input)
		c.add("Draft restored · not sent")
	}
}

// A picker temporarily replaces the editor, not the user's draft. A queue
// edit instead owns a second unsent input until the edit is submitted.
func (c *composer) unsentInput() agent.Input {
	var input agent.Input
	if c.draft != nil {
		input = *c.draft
	} else if c.picker == "" {
		input = c.currentInput()
	}
	// Filter each editor separately: a command appended to an ordinary message
	// would no longer have its command prefix at the start of the draft.
	input = messageDraft(input)
	if c.queueDraft != nil {
		return joinInputs(input, messageDraft(*c.queueDraft))
	}

	return input
}

func messageDraft(input agent.Input) agent.Input {
	if strings.HasPrefix(input.Text, "/") || strings.HasPrefix(input.Text, "!") {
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
