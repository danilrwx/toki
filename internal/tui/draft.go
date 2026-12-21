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

	if err := c.agent.Session().SaveDraft(safeDrafts(c.unsentInputs())...); err != nil {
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

// A parked edit and later review drafts outlive the submitted input.
func (c *chat) stageSubmission(input agent.Input) error {
	rest := c.recovered
	if c.queueDraft != nil {
		rest = append([]agent.Input{*c.queueDraft}, rest...)
	}

	rest = safeDrafts(rest)
	if agent.PossibleSecret(input.Text) {
		return c.agent.Session().SaveDraft(rest...)
	}

	return c.agent.Session().StageSubmission(input, rest)
}

func (c *chat) recoverDraft() {
	drafts, err := c.agent.Session().LoadDrafts()
	if err != nil {
		c.add("! " + err.Error())
		return
	}

	if len(drafts) > 0 {
		c.reviewDrafts(drafts)

		if !c.appearance.HideDraft {
			c.add("Draft restored · not sent")
		}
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

// Take ownership of the list. A subslice alone keeps the first draft's
// attachments alive even after the user clears the editor.
func (c *chat) reviewDrafts(drafts []agent.Input) {
	c.recovered = nil
	if len(drafts) == 0 {
		c.setDraft(agent.Input{})
		return
	}

	c.setDraft(drafts[0])

	drafts[0] = agent.Input{}
	if len(drafts) > 1 {
		c.recovered = drafts[1:]
		c.add("More drafts to review · not queued")
	}
}

func messageDraft(input agent.Input) agent.Input {
	if IsSlashCommand(strings.TrimSpace(input.Text)) || strings.HasPrefix(input.Text, "!") {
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
