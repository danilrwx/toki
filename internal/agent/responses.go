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
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

func responseCall(call call) map[string]string {
	return map[string]string{"type": "function_call", "call_id": call.ID, "name": call.Function.Name, "arguments": call.Function.Arguments}
}

// Stateless Responses requests must replay reasoning and function calls in order.
func (m generation) responsesBody(history []message) map[string]any {
	var input []any

	for _, msg := range history {
		switch {
		case msg.Role == "user" && len(msg.Images) > 0:
			parts := []map[string]string{{"type": "input_text", "text": msg.Content}}
			for _, url := range msg.Images {
				parts = append(parts, map[string]string{"type": "input_image", "image_url": url})
			}

			input = append(input, map[string]any{"role": "user", "content": parts})
		case msg.Role == "tool":
			input = append(input, map[string]string{"type": "function_call_output", "call_id": msg.CallID, "output": msg.Content})
		case len(msg.Items) > 0:
			for _, item := range msg.Items {
				input = append(input, item)
			}
		default:
			if msg.Content != "" || len(msg.Calls) == 0 {
				input = append(input, map[string]string{"role": msg.Role, "content": msg.Content})
			}

			for _, call := range msg.Calls {
				input = append(input, responseCall(call))
			}
		}
	}

	body := map[string]any{"model": m.ID, "input": input, "store": false, "stream": true, "include": []string{"reasoning.encrypted_content"}}
	if m.Reasoning != "" {
		body["reasoning"] = map[string]string{"effort": m.Reasoning}
	}

	return body
}

// Only the completed event authorizes a batch. Never act on argument deltas.
func (a *Limits) streamResponses(raw io.Reader, allowBash bool, preview func(string)) (completion, error) {
	scan := bufio.NewScanner(raw)
	scan.Buffer(nil, 8<<20+1)

	// Some gateways omit finalized text from the tool-only completion. Keep
	// only done events as a display fallback, never deltas or streamed calls.
	parts := make(map[int][]string)
	items := make(map[int][]string)

	for scan.Scan() {
		data, ok := bytes.CutPrefix(scan.Bytes(), []byte("data:"))
		if !ok {
			continue
		}

		var event struct {
			Type     string
			Index    *int `json:"output_index"`
			Delta    json.RawMessage
			Text     string
			Item     json.RawMessage
			Response json.RawMessage
		}
		if json.Unmarshal(data, &event) != nil {
			return completion{}, errors.New("malformed Responses event")
		}

		index := -1 // Compatibility with streams that omit output_index.
		if event.Index != nil {
			index = *event.Index
		}

		switch event.Type {
		case "response.output_text.delta":
			var text string
			if preview != nil && json.Unmarshal(event.Delta, &text) == nil && text != "" {
				preview(text)
			}
		case "response.output_text.done":
			parts[index] = append(parts[index], event.Text)
		case "response.output_item.done":
			var item responseItem
			if json.Unmarshal(event.Item, &item) != nil || item.Type != "message" {
				continue
			}

			if item.Role != "assistant" || item.Status != "" && item.Status != "completed" {
				delete(parts, index)
				continue
			}

			for _, part := range item.Content {
				if part.Type == "output_text" && part.Text != "" {
					items[index] = append(items[index], part.Text)
				}
			}
		case "codex.rate_limits":
			a.limitEvent(data)
		case "response.completed":
			reply, err := completed(event.Response, allowBash)
			if err == nil && len(reply.Calls) > 0 && reply.Content == "" {
				// Prefer an item's complete text only for its own output index.
				maps.Copy(parts, items)

				var text strings.Builder

				for _, i := range slices.Sorted(maps.Keys(parts)) {
					for _, part := range parts[i] {
						text.WriteString(part)
					}
				}

				reply.Content = text.String()
			}

			return reply, err
		case "error", "response.failed", "response.incomplete":
			return streamFailure(event.Type, data, event.Response)
		}
	}

	if err := scan.Err(); err != nil {
		return completion{}, err
	}

	return completion{}, errors.New("incomplete Responses stream")
}

type responseItem struct {
	Type, Status, Name, Arguments, Role string
	CallID                              string `json:"call_id"`
	Content                             []struct{ Type, Text, Refusal string }
}

func completed(data []byte, allowBash bool) (completion, error) {
	var r struct {
		Status string
		Output []json.RawMessage
		Usage  struct {
			Input   *int `json:"input_tokens"`
			Output  *int `json:"output_tokens"`
			Details struct {
				Cached *int `json:"cached_tokens"`
			} `json:"input_tokens_details"`
		}
	}

	decodeErr := json.Unmarshal(data, &r)

	var result completion
	result.setUsage(r.Usage.Input, r.Usage.Output, r.Usage.Details.Cached)

	if decodeErr != nil || r.Status != "completed" {
		return result, errors.New("incomplete model response")
	}

	msg := message{Role: "assistant", Items: r.Output}

	var text strings.Builder

	for _, raw := range r.Output {
		var item responseItem
		if json.Unmarshal(raw, &item) != nil || item.Status != "" && item.Status != "completed" {
			return result, errors.New("invalid Responses item")
		}

		switch item.Type {
		case "reasoning":
		case "message":
			if item.Role != "assistant" {
				return result, errors.New("unexpected response role")
			}

			for _, part := range item.Content {
				switch part.Type {
				case "output_text":
					text.WriteString(part.Text)
				case "refusal":
					text.WriteString(part.Refusal)
				default:
					return result, errors.New("unexpected response content")
				}
			}
		case "function_call":
			if !allowBash {
				return result, errors.New("unexpected tool call")
			}

			c := call{ID: item.CallID, Type: "function"}
			c.Function.Name = item.Name
			c.Function.Arguments = item.Arguments
			msg.Calls = append(msg.Calls, c)
		default:
			return result, fmt.Errorf("unexpected Responses item: %q", item.Type)
		}
	}

	msg.Content = text.String()
	if msg.Content == "" && len(msg.Calls) == 0 {
		return result, errors.New("empty response")
	}

	result.message = msg

	return result, nil
}
