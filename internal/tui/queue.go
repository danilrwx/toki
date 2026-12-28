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
	"fmt"
	"slices"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
)

const queueLimit = 16

type queuedInput struct {
	agent.Input
	id uint64
}

// The worker takes pending inputs under the same lock used by picker edits.
// Keep taken inputs until the session writer has confirmed their commit.
type steeringQueue struct {
	mu      sync.Mutex
	pending []queuedInput
	shown   int
	taken   []queuedInput
}

func (q *steeringQueue) push(item queuedInput) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.pending) == queueLimit {
		return false
	}

	q.pending = append(q.pending, item)

	return true
}

func (q *steeringQueue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()

	return len(q.pending)
}

func (q *steeringQueue) snapshot() []queuedInput {
	q.mu.Lock()
	defer q.mu.Unlock()

	return slices.Clone(q.pending)
}

func (q *steeringQueue) remove(id uint64) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	return removeQueued(&q.pending, id)
}

func (q *steeringQueue) reorder(id uint64, step int) {
	q.mu.Lock()
	defer q.mu.Unlock()

	reorderQueued(q.pending, id, step)
}

func reorderQueued(items []queuedInput, id uint64, step int) {
	i := slices.IndexFunc(items, func(item queuedInput) bool { return item.id == id })
	j := i + step

	if i >= 0 && j >= 0 && j < len(items) {
		items[i], items[j] = items[j], items[i]
	}
}

func removeQueued(items *[]queuedInput, id uint64) bool {
	for i, item := range *items {
		if item.id == id {
			*items = slices.Delete(*items, i, i+1)
			return true
		}
	}

	return false
}

// Keep Take from consuming the correction and starting a different command
// between the pending check and the detach.
func (q *steeringQueue) detachPending(tasks *agent.Tasks) int {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.pending) == 0 {
		return 0
	}

	return tasks.DetachForSteering()
}

func (q *steeringQueue) Take() []agent.Input {
	q.mu.Lock()
	defer q.mu.Unlock()

	var inputs []agent.Input
	for _, item := range q.pending {
		inputs = append(inputs, item.Input)
	}

	q.taken = append(q.taken, q.pending...)
	q.pending = nil

	return inputs
}

// Called after the worker has stopped. Restore in the original order,
// before messages which arrived while the request was in flight.
func (q *steeringQueue) finish(committed int, submitted *agent.Input, rolledBack []agent.Input, restore bool) {
	switch {
	case len(rolledBack) > 0:
		// A retry can carry multiple original inputs unknown to this editor.
		items := make([]queuedInput, len(rolledBack))
		for i, input := range rolledBack {
			items[i].Input = input
		}

		q.pending = append(items, q.pending...)
	case restore:
		if submitted != nil {
			q.taken = append([]queuedInput{{Input: *submitted}}, q.taken...)
		}

		q.pending = append(q.taken[min(committed, len(q.taken)):], q.pending...)
	}

	q.taken = nil
	q.shown = 0
}

func (q *steeringQueue) drain() []queuedInput {
	q.mu.Lock()
	defer q.mu.Unlock()

	items := q.pending
	q.pending = nil

	return items
}

func (q *steeringQueue) deliveredInputs() []agent.Input {
	q.mu.Lock()
	defer q.mu.Unlock()

	var items []agent.Input
	for _, item := range q.taken[q.shown:] {
		items = append(items, item.Input)
	}

	q.shown = len(q.taken)

	return items
}

func (q *steeringQueue) next() (agent.Input, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(q.pending) == 0 {
		return agent.Input{}, false
	}

	first := q.pending[0].Input
	q.pending = slices.Delete(q.pending, 0, 1)

	return first, true
}

func (c *chat) newQueued(text string) queuedInput {
	c.queueID++
	return queuedInput{Input: agent.Input{Text: text, Images: c.images}, id: c.queueID}
}

func (c *chat) afterDraftSent() {
	if c.queueDraft != nil {
		c.setDraft(*c.queueDraft)
		c.queueDraft = nil
	} else if len(c.recovered) > 0 {
		c.reviewDrafts(c.recovered)
	} else {
		c.images, c.pastes = nil, nil
		c.setInput("")
	}

	c.pos = len(c.history)
}

func (c *chat) pushSteering(value string) {
	if strings.TrimSpace(value) == "" {
		if len(c.images) == 0 {
			c.setInput("/steer ")
			return
		}

		value = imagePrompt
	}

	if c.steer.push(c.newQueued(value)) {
		c.afterDraftSent()
	} else {
		c.add("Steering queue full · draft kept")
	}
}

func (c *chat) enqueue(text string) {
	if c.cancel == nil || c.stopping || c.operation == generatingBrief || c.operation == compacting {
		return
	}

	if strings.TrimSpace(text) == "" && len(c.images) > 0 {
		text = imagePrompt
	}

	if strings.TrimSpace(text) == "" {
		c.setInput("/queue ")
		return
	}

	if len(c.queue) >= queueLimit {
		c.add("Queue full · draft kept")
		return
	}

	c.queue = append(c.queue, c.newQueued(c.expand(text)))
	c.afterDraftSent()
}

// A queued message starts its own turn only after a successful save. Late
// steering still takes precedence. The existing pulse timer continues.
func (c *chat) continueWork(ok bool) tea.Cmd {
	if c.nextModel != nil {
		next := c.nextModel

		c.nextModel = nil
		if !c.applyModel(*next) {
			ok = false
		}
	}

	if c.nextEffort != nil {
		label := *c.nextEffort
		c.nextEffort = nil

		effort := label
		if effort == "default" {
			effort = ""
		}

		if !slices.Contains(c.efforts(), label) {
			c.add("! Reasoning level not available for the selected model")

			ok = false
		} else if err := c.agent.SetEffort(effort); err != nil {
			c.add("! " + err.Error())

			ok = false
		} else {
			c.add("Reasoning · " + label)
		}
	}

	if c.nextTitle != nil {
		title := *c.nextTitle

		c.nextTitle = nil
		c.renameSession(title)
	}

	if c.steer.Len() == 0 && len(c.queue) == 0 {
		c.queuePicker = nil
		if c.queueDraft == nil || ok && !c.stopping {
			return nil
		}
	}

	if !ok || c.stopping {
		c.recoverPending()
		c.add("Not sent · restored to draft")

		return nil
	}

	if first, ok := c.steer.next(); ok {
		c.showDelivered()
		c.showQueuedInput(first)

		cmd := c.runTurn(first)
		c.submitted = &first

		return cmd
	}

	next := c.queue[0].Input
	c.queue = slices.Delete(c.queue, 0, 1)
	c.showQueuedInput(next)

	cmd := c.runTurn(next)
	c.submitted = &next

	return cmd
}

// Bubble Tea v1 exposes unrecognized CSI sequences as a printable byte list.
// Only check non-key messages: pasted text must never trigger shortcuts.
func extendedKey(msg tea.Msg) (tea.KeyMsg, bool) {
	if _, ok := msg.(tea.KeyMsg); ok {
		return tea.KeyMsg{}, false
	}

	seq, ok := msg.(fmt.Stringer)
	if !ok {
		return tea.KeyMsg{}, false
	}

	switch seq.String() {
	case "?CSI[49 51 59 53 117]?", // CSI 13;5u (CSI-u)
		"?CSI[50 55 59 53 59 49 51 126]?": // CSI 27;5;13~ (xterm)
		return tea.KeyMsg{Type: tea.KeyF20}, true
	case "?CSI[49 51 59 51 117]?", // CSI 13;3u (Alt+Enter)
		"?CSI[50 55 59 51 59 49 51 126]?": // CSI 27;3;13~ (xterm)
		return tea.KeyMsg{Type: tea.KeyF19}, true
	case "?CSI[50 55 117]?", // CSI 27u
		"?CSI[50 55 59 49 117]?",          // CSI 27;1u
		"?CSI[50 55 59 49 58 49 117]?",    // CSI 27;1:1u (press, not release)
		"?CSI[50 55 59 49 59 50 55 126]?": // CSI 27;1;27~ (xterm)
		return tea.KeyMsg{Type: tea.KeyEsc}, true
	}

	return tea.KeyMsg{}, false
}

func (c *chat) queueHeight() int {
	if c.queuePicker != nil {
		return c.queuePickerHeight()
	}

	return c.queuePreviewHeight(c.steer.Len())
}

func (c *chat) queuePreviewHeight(steering int) int {
	n := steering + len(c.queue)
	if n == 0 {
		return 0
	}

	return min(min(n, 4)+1, max(0, c.height-c.editorRows()-4-c.activityRows()))
}

func (c *chat) showQueuedInput(input agent.Input) {
	if c.pos == len(c.history) {
		c.pos++
	}

	c.history = append(c.history, input)
	c.thread = append(c.thread, promptEntry(input.Text, len(input.Images)))
	c.reflow()
}

func (c *chat) showDelivered() {
	for _, input := range c.steer.deliveredInputs() {
		c.showQueuedInput(input)
	}
}

func (c *chat) recoverPending() {
	updates := c.steer.drain()
	if len(updates)+len(c.queue) == 0 && c.queueDraft == nil {
		return
	}

	inputs := make([]agent.Input, 0, len(updates)+len(c.queue)+1)
	for _, msg := range append(updates, c.queue...) {
		inputs = append(inputs, msg.Input)
	}

	inputs = append(inputs, c.unsentInputs()...)
	c.queue, c.queuePicker, c.queueDraft, c.draft = nil, nil, nil, nil
	c.picker = ""
	c.reviewDrafts(recoveryDrafts(inputs))
	c.draftDirty = true
}

// queueShortcutLabel lists the enabled key bindings for queuing a message.
func (c *chat) queueShortcutLabel() string {
	var keys []string
	if c.cfg.QueueCtrlQEnabled() {
		keys = append(keys, "Ctrl+Q")
	}

	if c.cfg.QueueCtrlEnterEnabled() {
		keys = append(keys, "Ctrl+Enter")
	}

	if c.cfg.QueueAltEnterEnabled() {
		keys = append(keys, "Alt+Enter")
	}

	if len(keys) == 0 {
		return "type /queue"
	}

	return strings.Join(keys, "/")
}

func (c *chat) queueShortcutHint() string {
	return "Enter Redirect this task · " + c.queueShortcutLabel() + " Queue next task"
}
