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
	"fmt"
	"math"
	"strings"
)

const AnthropicVersion = "2023-06-01"

type anthropicMessage struct {
	Role    string           `json:"role"`
	Content []map[string]any `json:"content"`
}

func (input modelRequest) anthropicBody() map[string]any {
	var system []string

	messages := make([]anthropicMessage, 0, len(input.history))

	add := func(role string, blocks []map[string]any) {
		if len(blocks) == 0 {
			return
		}

		if n := len(messages); n > 0 && messages[n-1].Role == role {
			messages[n-1].Content = append(messages[n-1].Content, blocks...)
			return
		}

		messages = append(messages, anthropicMessage{role, blocks})
	}
	for _, msg := range input.history {
		var blocks []map[string]any
		if msg.Content != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": msg.Content})
		}

		switch msg.Role {
		case "system":
			if msg.Content != "" {
				system = append(system, msg.Content)
			}
		case "user", "tool":
			for _, img := range msg.Images {
				prefix, data, ok := strings.Cut(img, ",")
				media, inline := strings.CutPrefix(prefix, "data:")

				media, encoded := strings.CutSuffix(media, ";base64")
				if !ok || !inline || !encoded || data == "" || media != "image/png" && media != "image/jpeg" && media != "image/gif" && media != "image/webp" {
					blocks = append(blocks, map[string]any{"type": "text", "text": "[Image unavailable in this API]"})
					continue
				}

				blocks = append(blocks, map[string]any{"type": "image", "source": map[string]string{"type": "base64", "media_type": media, "data": data}})
			}

			if msg.Role == "tool" {
				var content any = msg.Content
				if len(msg.Images) > 0 {
					content = blocks
				}

				blocks = []map[string]any{{"type": "tool_result", "tool_use_id": msg.CallID, "content": content}}
			}

			add("user", blocks)
		case "assistant":
			for _, c := range msg.Calls {
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": c.ID, "name": c.Function.Name, "input": json.RawMessage(c.Function.Arguments)})
			}

			add("assistant", blocks)
		}
	}

	limit := input.model.MaxOutputTokens
	if limit <= 0 {
		limit = 4096
	}

	body := map[string]any{"model": input.model.ID, "max_tokens": limit, "messages": messages}
	if len(system) > 0 {
		body["system"] = strings.Join(system, "\n\n")
	}

	if input.mode == withTools {
		tools := []map[string]any{{"name": "bash", "description": "Run Bash in the project. Batch related checks; filter large output.", "input_schema": map[string]any{"type": "object", "properties": map[string]any{"command": map[string]string{"type": "string"}}, "required": []string{"command"}, "additionalProperties": false}}}
		for _, t := range input.tools {
			tools = append(tools, map[string]any{"name": t.Name, "description": t.Description, "input_schema": t.Parameters})
		}

		body["tools"] = tools
	}

	return body
}

// Native Messages counts input, cache read and cache creation separately.
// Normalize to Toki's inclusive input counter; keep writes for pricing.
type anthropicReply struct {
	Role    string
	Stop    string `json:"stop_reason"`
	Error   *providerFailure
	Content []anthropicBlock
	Usage   anthropicUsage
}

func parseAnthropic(raw []byte, allowTools bool) (completion, error) {
	var r anthropicReply

	err := json.Unmarshal(raw, &r)
	if err != nil {
		err = errors.New("malformed Anthropic Messages response")
	}

	return r.validate(allowTools, err)
}

func (r anthropicReply) validate(allowTools bool, err error) (completion, error) {
	result := r.Usage.completion()

	if err != nil {
		return result, err
	}

	if r.Error != nil {
		if anthropicContextError(r.Error.Message) {
			return result, diagnosticError{fmt.Errorf("anthropic messages: %w", errContextFull)}
		}

		if err := r.Error.diagnostic(); err != nil {
			return result, diagnosticError{err}
		}

		return result, diagnosticError{errors.New("anthropic messages: request rejected")}
	}

	if r.Role != "assistant" {
		return result, errors.New("invalid Anthropic Messages role")
	}

	var (
		msg  message
		text strings.Builder
	)

	for _, b := range r.Content {
		switch b.Type {
		case "text":
			text.WriteString(b.Text)
		case "thinking", "redacted_thinking": // Do not feed reasoning blocks back in requests without thinking enabled.
		case "tool_use":
			var args map[string]json.RawMessage
			if !allowTools || b.ID == "" || b.Name == "" || json.Unmarshal(b.Input, &args) != nil || args == nil {
				return result, errors.New("invalid Anthropic tool call")
			}

			c := call{ID: b.ID, Type: "function"}
			c.Function.Name = b.Name
			c.Function.Arguments = string(b.Input)
			msg.Calls = append(msg.Calls, c)
		default:
			return result, errors.New("unsupported Anthropic Messages content block")
		}
	}

	msg.Role = "assistant"
	msg.Content = text.String()

	switch r.Stop {
	case "tool_use":
		if len(msg.Calls) == 0 {
			return result, errors.New("missing Anthropic tool calls")
		}
	case "end_turn", "stop_sequence":
		if len(msg.Calls) != 0 || msg.Content == "" {
			return result, errors.New("invalid Anthropic final reply")
		}
	case "max_tokens":
		return result, diagnosticError{errors.New("anthropic messages: max_tokens")}
	case "refusal":
		return result, diagnosticError{errors.New("anthropic messages: refusal")}
	default:
		return result, errors.New("incomplete Anthropic Messages reply")
	}

	result.message = msg

	return result, nil
}

// Anthropic returns invalid_request_error with a specific text prefix for
// oversized prompts. Never echo the body or retry ambiguous error text.
func anthropicContextError(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	return strings.HasPrefix(text, "prompt is too long:")
}

type anthropicBlock struct {
	Type, Text, ID, Name string
	Input                json.RawMessage
}

type anthropicUsage struct {
	Input  *int `json:"input_tokens"`
	Output *int `json:"output_tokens"`
	Read   int  `json:"cache_read_input_tokens"`
	Write  int  `json:"cache_creation_input_tokens"`
}

func (u anthropicUsage) completion() completion {
	var result completion

	if u.Input != nil && *u.Input >= 0 && u.Read >= 0 && u.Write >= 0 && *u.Input <= math.MaxInt-u.Read && *u.Input+u.Read <= math.MaxInt-u.Write {
		total := *u.Input + u.Read + u.Write
		result.setUsage(&total, u.Output, &u.Read)
		result.cacheWrite = u.Write
	} else {
		result.setUsage(nil, u.Output, nil)
	}

	return result
}
