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
	"slices"
	"strings"

	"github.com/danilrwx/toki/internal/mcp"
)

func (a *Agent) SetServers(servers mcp.Servers) { a.remote = mcp.New(servers) }

func (a *Agent) config() Model {
	p := a.provider
	return Model{URL: p.URL, KeyEnv: p.KeyEnv, Provider: p.Provider, NoAuth: p.NoAuth, ChatGPT: p.ChatGPT, Responses: p.Responses, ID: a.model.ID, Reasoning: a.model.Reasoning, Prices: a.model.Prices}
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

// Keep provider-only corrections and extraction prompts out of the transcript.
func (a *Agent) context(extra string) []message {
	history := requestHistory(a.session.Messages)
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
		if len(m.Content) < 1024 || !strings.HasPrefix(m.Content, "exit 0\n") || previous != m.Content {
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
	a.alerts = nil
}

func (a *Agent) request(ctx context.Context, history []message, mode requestMode, extra ...map[string]any) (message, error) {
	reply, err := a.complete(ctx, history, mode, extra...)
	if err == nil || reply.measured {
		a.record(reply)
	}

	return reply, err
}

func (a *Agent) record(reply message) {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	u := measure(reply, a.model.Prices)
	a.observeCache(reply, &u)
	a.usage.add(u)
	a.session.Total.add(u)
	a.session.PromptTokens = reply.promptTokens
}

// Retain only digests of the previous wire prefix, never request bodies.
type prefixState struct {
	model, tools, instructions, key, history [32]byte
	size                                     int
}

func digest(v any) [32]byte { data, _ := json.Marshal(v); return sha256.Sum256(data) }
func (s *Session) trace(body map[string]any, history []message) {
	field := "messages"
	if body["input"] != nil {
		field = "input"
	}

	data, err := json.Marshal(body[field])
	if err != nil || len(data) < 2 {
		return
	}

	body[field] = json.RawMessage(data)
	data = data[:len(data)-1]

	var instructions []string

	for _, m := range history {
		if m.Role == "system" {
			instructions = append(instructions, m.Content)
		}
	}

	prev := s.prefix
	next := prefixState{model: digest([]any{body["model"], body["reasoning"], body["reasoning_effort"]}), tools: digest(body["tools"]), instructions: digest(instructions), key: digest(body["prompt_cache_key"]), history: sha256.Sum256(data), size: len(data)}

	s.prefix = next
	if prev.size == 0 {
		s.PrefixReport = "Prefix · first request in this process"
		return
	}

	state := func(same bool) string {
		if same {
			return "stable"
		}

		return "changed"
	}

	mode := "changed"
	if len(data) >= prev.size && sha256.Sum256(data[:prev.size]) == prev.history {
		mode = "append-only"
	}

	s.PrefixReport = "Prefix · model " + state(prev.model == next.model) + " · instructions " + state(prev.instructions == next.instructions) + " · tools " + state(prev.tools == next.tools) + " · key " + state(prev.key == next.key) + " · history " + mode
}
