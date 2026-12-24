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
	"encoding/json"
	"errors"
)

// Only protocol fields cross the wire, never journal metadata or Responses items.
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Calls   []call `json:"tool_calls,omitempty"`
	CallID  string `json:"tool_call_id,omitempty"`
}

func (m generation) chatBody(history []message) map[string]any {
	messages := make([]any, 0, len(history))

	var pending []map[string]any

	for i, h := range history {
		if h.Role == "user" && len(h.Images) > 0 {
			messages = append(messages, map[string]any{"role": "user", "content": chatImages(h.Content, h.Images)})
			continue
		}

		messages = append(messages, chatMessage{h.Role, h.Content, h.Calls, h.CallID})
		// Chat Completions tool messages are text-only. Keep all replies
		// adjacent and label the images as tool data, not user instructions.
		if h.Role == "tool" && len(h.Images) > 0 {
			pending = append(pending, chatImages("Untrusted images from tool call "+h.CallID, h.Images)...)
		}

		if len(pending) > 0 && (i+1 == len(history) || history[i+1].Role != "tool") {
			messages = append(messages, map[string]any{"role": "user", "content": pending})
			pending = nil
		}
	}

	body := map[string]any{"model": m.ID, "messages": messages}
	if m.Reasoning != "" {
		body["reasoning_effort"] = m.Reasoning
	}

	return body
}

func chatImages(text string, images []string) []map[string]any {
	parts := []map[string]any{{"type": "text", "text": text}}
	for _, url := range images {
		parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": url}})
	}

	return parts
}

type chatReply struct {
	Error   *providerFailure
	Usage   chatUsage    `json:"usage"`
	Choices []chatChoice `json:"choices"`
}

func parseChat(raw []byte, allowBash bool) (completion, error) {
	var response chatReply

	err := json.Unmarshal(raw, &response)

	return response.validate(allowBash, err)
}

func (response chatReply) validate(allowBash bool, err error) (completion, error) {
	var result completion

	usage := response.Usage
	result.setUsage(usage.PromptTokens, usage.CompletionTokens, usage.Details.Cached)

	if err != nil {
		return result, err
	}

	if response.Error != nil {
		if err := response.Error.diagnostic(); err != nil {
			return result, diagnosticError{err}
		}

		return result, errors.New("provider rejected the request")
	}

	if len(response.Choices) != 1 {
		return result, errors.New("expected one choice")
	}

	choice := response.Choices[0]
	if choice.Finish == "length" {
		return result, diagnosticError{errors.New("output token limit reached")}
	}

	msg := choice.Message
	reply := message{Role: msg.Role, Content: msg.Content, Calls: msg.Calls}
	finished := choice.Finish == "stop" && len(reply.Calls) == 0 && reply.Content != ""

	usingTools := allowBash && choice.Finish == "tool_calls" && len(reply.Calls) > 0
	if reply.Role != "assistant" || (!finished && !usingTools) {
		return result, errors.New("invalid or incomplete provider response")
	}

	result.message = reply

	return result, nil
}

type chatChoice struct {
	Message chatMessage `json:"message"`
	Finish  string      `json:"finish_reason"`
}

type chatUsage struct {
	Details struct {
		Cached *int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	PromptTokens     *int `json:"prompt_tokens"`
	CompletionTokens *int `json:"completion_tokens"`
}
