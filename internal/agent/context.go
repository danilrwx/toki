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

package agent

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// A skill activated mid-chat is a new instruction, not a rewrite of the system prefix.
func (a *Agent) AddSkill(text string) {
	if text == "" || slices.Contains(a.pendingSkills, text) {
		return
	}

	for i, msg := range a.session.Messages {
		if i >= a.session.DirectoryStart && msg.Role == "system" && (msg.Content == text || i == 0 && strings.TrimPrefix(msg.Content, prompt) == text) {
			return
		}
	}

	a.pendingSkills = append(a.pendingSkills, text)
}

func (a *Agent) replayOrigin() string {
	return fmt.Sprintf("%x", digest([]any{a.provider, a.model.ID}))
}

func (a *Agent) foreignReplay(m message, origin string) bool {
	return m.ReplayOrigin != "" && m.ReplayOrigin != origin || m.ReplayOrigin == "" && a.session.PortableReplay
}

func (a *Agent) portableHistory(history []message) []message {
	origin := a.replayOrigin()
	copied := false

	var remap map[string]string

	for i, m := range history {
		if m.Role == "assistant" {
			remap = nil

			foreign := a.foreignReplay(m, origin)
			if !foreign || len(m.Items) == 0 && len(m.Calls) == 0 {
				continue
			}

			m.Items = nil
			if len(m.Calls) > 0 {
				// Call IDs need only be unique in the projected conversation. Foreign
				// APIs may reuse IDs or use syntax that the target does not accept.
				m.Calls = slices.Clone(m.Calls)

				remap = make(map[string]string, len(m.Calls))
				for j := range m.Calls {
					id := fmt.Sprintf("call_toki_%d_%d", i, j)
					remap[m.Calls[j].ID] = id
					m.Calls[j].ID = id
				}
			}
		} else if m.Role == "tool" {
			id := remap[m.CallID]
			if id == "" {
				continue
			}

			m.CallID = id
		} else {
			continue
		}

		if !copied {
			history = slices.Clone(history)
			copied = true
		}

		history[i] = m
	}

	return history
}

// Keep provider-only corrections and extraction prompts out of the transcript.
func (a *Agent) context(extra string) []message {
	history := a.session.projection()
	if extra != "" {
		history = append(history, message{Role: "user", Content: extra})
	}

	return history
}

// identicalRepeat marks an exact copy of an earlier result of the same command.
const identicalRepeat = "exit 0\n[Output byte-for-byte identical to the previous result of this same Bash command.]"

// Only shorten later results. The projection of any prefix must stay the same
// after appending messages, including after a fork or a process restart.
func requestHistory(messages []message) []message {
	history := slices.Clip(messages)

	type prior struct{ index, depth int }

	last := make(map[string]prior)
	copied := false

	for i, m := range messages {
		if m.Role != "tool" || m.Command == "" || strings.HasSuffix(m.Command, " # raw") {
			continue
		}

		prev, seen := last[m.Command]

		last[m.Command] = prior{index: i}
		if !seen || len(m.Content) < 1024 || !m.BashOK {
			continue
		}

		base := messages[prev.index]
		exact := base.Content == m.Content

		var text string

		switch {
		case exact:
			text = identicalRepeat
		case prev.depth < 3:
			text = readDiff(base, m)
		}

		if text == "" {
			continue
		}

		if !exact {
			prev.depth++
		}

		last[m.Command] = prior{index: i, depth: prev.depth}

		if !copied {
			history = slices.Clone(messages)
			copied = true
		}

		history[i].Content = text
		history[i].fileDiff = !exact
	}

	return history
}

// LastInput is the most recent request, not the sum of all steps in a turn.
func (a *Agent) LastInput() int {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	return a.session.PromptTokens
}

// Estimate only the tail not yet accounted for in provider usage. As in Pi,
// four text characters or a fraction thereof count as one token. Images are
// estimated per attachment, never by the length of their base64 encoding.
func estimateTokens(messages []message) int {
	total := 0

	for _, m := range messages {
		chars := utf8.RuneCountInString(m.Content)
		for _, call := range m.Calls {
			chars += utf8.RuneCountInString(call.Function.Name) + utf8.RuneCountInString(call.Function.Arguments)
		}

		total += (chars+3)/4 + imageTokenEstimate*len(m.Images)
	}

	return total
}

func (a *Agent) projectContext(tail []message) {
	extra := estimateTokens(tail)

	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	a.projected = a.session.contextSize() + extra
}

// Older journals have only the last cache sample.
func (s *Session) contextSize() int {
	if s.ContextTokens > 0 {
		return s.ContextTokens
	}

	if s.PromptTokens > 0 && s.Cache.Input == s.PromptTokens {
		return s.PromptTokens + s.Cache.Output
	}

	return s.PromptTokens
}

func (a *Agent) ContextSize() (int, bool) {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	if a.projected > 0 {
		return a.projected, true
	}

	n := a.session.contextSize()

	return n, a.session.Estimated || n > 0 && a.session.PromptTokens == 0
}

// Caller holds usageMu.
