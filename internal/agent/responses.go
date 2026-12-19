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
	"strings"
)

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
			input = append(input, map[string]string{"role": msg.Role, "content": msg.Content})
		}
	}

	body := map[string]any{"model": m.ID, "input": input, "store": false, "stream": true, "include": []string{"reasoning.encrypted_content"}}
	if m.Reasoning != "" {
		body["reasoning"] = map[string]string{"effort": m.Reasoning}
	}

	return body
}

// Only the completed event authorizes a batch. Never act on argument deltas.
func parseResponses(raw io.Reader, allowBash bool) (message, error) {
	scan := bufio.NewScanner(raw)
	scan.Buffer(nil, 8<<20+1)

	for scan.Scan() {
		data, ok := bytes.CutPrefix(scan.Bytes(), []byte("data:"))
		if !ok {
			continue
		}

		var event struct {
			Type     string
			Response json.RawMessage
		}
		if json.Unmarshal(data, &event) != nil {
			return message{}, errors.New("malformed Responses event")
		}

		switch event.Type {
		case "response.completed":
			return completed(event.Response, allowBash)
		case "response.incomplete":
			partial, _ := completed(event.Response, false)
			partial.Calls = nil

			return partial, errors.New("incomplete model response")
		case "error", "response.failed":
			return message{}, fmt.Errorf("OpenAI Responses: %s", event.Type)
		}
	}

	if err := scan.Err(); err != nil {
		return message{}, err
	}

	return message{}, errors.New("incomplete Responses stream")
}

func completed(data []byte, allowBash bool) (message, error) {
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
	if json.Unmarshal(data, &r) != nil {
		return message{}, errors.New("incomplete model response")
	}

	msg := message{Role: "assistant", Items: r.Output}
	if r.Status != "completed" {
		msg.setUsage(r.Usage.Input, r.Usage.Output, r.Usage.Details.Cached)
		return msg, errors.New("incomplete model response")
	}

	var text strings.Builder

	for _, raw := range r.Output {
		var item struct {
			Type, Status, Name, Arguments, Role string
			CallID                              string `json:"call_id"`
			Content                             []struct{ Type, Text, Refusal string }
		}
		if json.Unmarshal(raw, &item) != nil || item.Status != "" && item.Status != "completed" {
			return message{}, errors.New("invalid Responses item")
		}

		switch item.Type {
		case "reasoning":
		case "message":
			if item.Role != "assistant" {
				return message{}, errors.New("unexpected response role")
			}

			for _, part := range item.Content {
				switch part.Type {
				case "output_text":
					text.WriteString(part.Text)
				case "refusal":
					text.WriteString(part.Refusal)
				default:
					return message{}, errors.New("unexpected response content")
				}
			}
		case "function_call":
			if !allowBash {
				return message{}, errors.New("unexpected tool call")
			}

			c := call{ID: item.CallID, Type: "function"}
			c.Function.Name = item.Name
			c.Function.Arguments = item.Arguments
			msg.Calls = append(msg.Calls, c)
		default:
			return message{}, fmt.Errorf("unexpected Responses item: %q", item.Type)
		}
	}

	msg.Content = text.String()
	if msg.Content == "" && len(msg.Calls) == 0 {
		return message{}, errors.New("empty response")
	}

	msg.setUsage(r.Usage.Input, r.Usage.Output, r.Usage.Details.Cached)

	return msg, nil
}
