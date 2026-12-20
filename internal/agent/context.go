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
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/danilrwx/toki/internal/mcp"
)

func (a *Agent) SetServers(servers mcp.Servers) {
	a.newTools = func() tools { return mcp.New(servers) }
	a.remote = a.newTools()
}

func (a *Agent) config() Model {
	p := a.provider
	return Model{URL: p.URL, KeyEnv: p.KeyEnv, Provider: p.Provider, NoAuth: p.NoAuth, ChatGPT: p.ChatGPT, Responses: p.Responses, Anthropic: p.Anthropic, AnthropicBearer: p.AnthropicBearer, MaxOutputTokens: a.model.MaxOutputTokens, ID: a.model.ID, Reasoning: a.model.Reasoning, Prices: a.model.Prices}
}

// A skill activated mid-chat is a new instruction, not a rewrite of the system prefix.
func (a *Agent) AddSkill(text string) {
	if text == "" || slices.Contains(a.pendingSkills, text) {
		return
	}

	for i, msg := range a.session.Messages {
		if msg.Role == "system" && (msg.Content == text || i == 0 && strings.TrimPrefix(msg.Content, prompt) == text) {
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

// Only shorten later results. The projection of any prefix must stay the same
// after appending messages, including after a fork or a process restart.
func requestHistory(messages []message) []message {
	history := slices.Clip(messages)
	last := make(map[string]string)
	copied := false

	for i, m := range messages {
		if m.Role != "tool" || m.Command == "" || strings.HasSuffix(m.Command, " # raw") {
			continue
		}

		previous := last[m.Command]

		last[m.Command] = m.Content
		if len(m.Content) < 1024 || !m.BashOK || previous != m.Content {
			continue
		}

		if !copied {
			history = slices.Clone(messages)
			copied = true
		}

		history[i].Content = "exit 0\n[Output byte-for-byte identical to the previous result of this same Bash command.]"
	}

	return history
}

func (a *Agent) resetUsage() {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	a.usage = Usage{}
	a.lastRequest = Usage{}
	a.alerts = nil
}

func (a *Agent) request(ctx context.Context, history []message, mode requestMode, extra []mcp.Definition) (completion, error) {
	reply, err := a.complete(ctx, history, mode, extra)
	if err == nil {
		a.record(reply)
	} else if reply.reported() {
		// A rejected reply was billed but never joined the working context.
		a.usageMu.Lock()
		a.account(reply)
		a.usageMu.Unlock()
	}

	return reply, err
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

		total += (chars+3)/4 + 1200*len(m.Images)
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
func (a *Agent) account(reply completion) {
	u := measure(reply, a.model.Prices)
	a.observeCache(reply, &u)
	a.lastRequest = u
	a.usage.add(u)
	a.session.LastTurn = a.usage
	a.track(u, false)
}

func (a *Agent) record(reply completion) {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	a.account(reply)
	a.session.Estimated = false
	a.session.PromptTokens = reply.promptTokens

	a.session.ContextTokens = reply.promptTokens + reply.completionTokens
	if reply.promptTokens == 0 {
		a.session.ContextTokens = a.projected + estimateTokens([]message{reply.message})
	}

	a.projected = 0
}

// Retain only digests of the previous wire prefix, never request bodies.
type prefixState struct {
	names                                    []string
	model, tools, instructions, key, history [32]byte
	size                                     int
}

func digest(v any) [32]byte { data, _ := json.Marshal(v); return sha256.Sum256(data) }

type PrefixReport struct {
	Known, First, Model, Tools, Instructions, Key, AppendOnly bool
	Added, Removed                                            []string `json:",omitempty"`
}

// Only names of advertised functions enter diagnostics, not their schemas or arguments.
func toolNames(defs any) []string {
	items, _ := defs.([]any)

	var names []string

	for _, item := range items {
		if _, ok := item.(json.RawMessage); ok {
			names = append(names, "bash")
			continue
		}

		fn, _ := item.(map[string]any)
		if nested, ok := fn["function"].(map[string]any); ok {
			fn = nested
		}

		if name, ok := fn["name"].(string); ok {
			names = append(names, name)
		}
	}

	return names
}

func trace(prev prefixState, body map[string]any, history []message) (prefixState, PrefixReport) {
	field := "messages"
	if body["input"] != nil {
		field = "input"
	}

	data, err := json.Marshal(body[field])
	if err != nil || len(data) < 2 {
		return prev, PrefixReport{}
	}

	body[field] = json.RawMessage(data)
	data = data[:len(data)-1]

	var instructions []string

	for _, m := range history {
		if m.Role == "system" {
			instructions = append(instructions, m.Content)
		}
	}

	next := prefixState{model: digest([]any{body["model"], body["reasoning"], body["reasoning_effort"]}), tools: digest(body["tools"]), instructions: digest(instructions), key: digest(body["prompt_cache_key"]), history: sha256.Sum256(data), size: len(data)}

	next.names = toolNames(body["tools"])

	report := PrefixReport{
		Known: true, First: prev.size == 0, Model: prev.model == next.model, Tools: prev.tools == next.tools,
		Instructions: prev.instructions == next.instructions, Key: prev.key == next.key,
		AppendOnly: len(data) >= prev.size && sha256.Sum256(data[:prev.size]) == prev.history,
	}
	if !report.First && !report.Tools {
		for _, name := range next.names {
			if !slices.Contains(prev.names, name) {
				report.Added = append(report.Added, name)
			}
		}

		for _, name := range prev.names {
			if !slices.Contains(next.names, name) {
				report.Removed = append(report.Removed, name)
			}
		}
	}

	return next, report
}

// ContextStats measures projected history, not tokenizer output. Image URLs
// and encrypted reasoning are opaque; their byte sizes are not token costs.
type ContextStats struct {
	ArchivedTools, ArchivedImages, ArchivedReplies, Stale          int
	Budget                                                         int
	Paused                                                         bool
	User, Assistant, Instructions, Tools, Calls, Reasoning, Images int
	Prompts, Results, Attachments, Repeats, SavedBytes             int
}

// ContextStats is only requested by the idle UI. Never expose message text.
func (a *Agent) ContextStats() ContextStats {
	stats := ContextStats{Budget: int(a.contextPolicy.Budget), Paused: a.session.ContextPaused}

	archived := make(map[int]bool)
	for _, e := range a.session.Archived {
		archived[e.Index] = true
		switch m := a.session.Messages[e.Index]; m.Role {
		case "assistant":
			stats.ArchivedReplies++
		case "user":
			stats.ArchivedImages += len(m.Images)
		case "tool":
			stats.ArchivedTools++
		}

		if e.Stale {
			stats.Stale++
		}
	}

	for i, m := range a.context("") {
		switch m.Role {
		case "system":
			stats.Instructions += len(m.Content)
		case "user":
			stats.Prompts++
			stats.User += len(m.Content)

			stats.Attachments += len(m.Images)
			for _, url := range m.Images {
				stats.Images += len(url)
			}
		case "tool":
			stats.Results++

			stats.Tools += len(m.Content)
			if saved := len(a.session.Messages[i].Content) - len(m.Content); saved > 0 && !archived[i] {
				stats.Repeats++
				stats.SavedBytes += saved
			}
		case "assistant":
			stats.Assistant += len(m.Content)
			for _, call := range m.Calls {
				stats.Calls += len(call.Function.Arguments)
			}

			if a.provider.Responses {
				for _, raw := range m.Items {
					if reasoningItem(raw) {
						stats.Reasoning += len(raw)
					}
				}
			}
		}
	}

	for _, skill := range a.pendingSkills {
		stats.Instructions += len(skill)
	}

	return stats
}
