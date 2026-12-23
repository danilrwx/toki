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

var errStream = errors.New("invalid or incomplete model stream")

// A clean EOF before the terminal event is distinct from malformed events.
var errStreamDisconnected = fmt.Errorf("%w: stream closed before completion", errStream)

// A stop reason alone is not a commit: Chat sends usage before [DONE],
// and Messages ends with message_stop. Keep counters even on a broken stream.
func streamMessages(raw io.Reader, anthropic, tools bool, preview func(string)) (completion, error) {
	if anthropic {
		var stream messagesStream

		err := readSSE(raw, func(data []byte) (bool, error) {
			text, done, err := stream.event(data)
			if err != nil || text == "" || preview == nil {
				return done, err
			}

			preview(text)

			return done, nil
		})

		return stream.reply.validate(tools, err)
	}

	var stream chatStream

	err := readSSE(raw, func(data []byte) (bool, error) {
		text, done, err := stream.event(data)
		if err != nil || text == "" || preview == nil {
			return done, err
		}

		preview(text)

		return done, nil
	})

	return stream.reply.validate(tools, err)
}

// SSE lines can hold a complete Responses item or its final event, so do not
// cap a single line or the whole response. Memory stays proportional to the
// response, which the caller must hold to validate and replay it.
func readSSE(raw io.Reader, handle func(data []byte) (bool, error)) error {
	reader := bufio.NewReader(raw)

	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			line = bytes.TrimSuffix(line, []byte("\n"))
			line = bytes.TrimSuffix(line, []byte("\r"))

			if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
				done, eventErr := handle(bytes.TrimSpace(data))
				if eventErr != nil {
					return eventErr
				}

				if done {
					return nil
				}
			}
		}

		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}

			return err
		}
	}

	return errStreamDisconnected
}

type chatStream struct {
	reply chatReply
	text  strings.Builder
	args  []strings.Builder
}

func (s *chatStream) event(data []byte) (string, bool, error) {
	r := &s.reply
	if bytes.Equal(data, []byte("[DONE]")) {
		if len(r.Choices) != 1 || r.Choices[0].Finish == "" {
			return "", false, errStream
		}

		msg := &r.Choices[0].Message

		msg.Content = s.text.String()
		for i := range msg.Calls {
			msg.Calls[i].Function.Arguments = s.args[i].String()
		}

		return "", true, nil
	}

	var chunk struct {
		Usage   *chatUsage
		Error   *providerFailure
		Choices []struct {
			Index  int
			Finish string `json:"finish_reason"`
			Delta  json.RawMessage
		}
	}
	if json.Unmarshal(data, &chunk) != nil {
		return "", false, errStream
	}

	if chunk.Usage != nil {
		r.Usage = *chunk.Usage
	}

	if chunk.Error != nil {
		r.Error = chunk.Error
		return "", true, nil
	}

	if len(chunk.Choices) == 0 {
		return "", false, nil
	}

	if len(chunk.Choices) != 1 || chunk.Choices[0].Index != 0 {
		return "", false, errStream
	}

	if len(r.Choices) == 0 {
		r.Choices = []chatChoice{{}}
	}

	choice := &r.Choices[0]
	next := chunk.Choices[0]

	if choice.Finish != "" {
		// Some gateways report usage with an empty choice instead of choices: [].
		// This trailer cannot change the reply and does not replace [DONE].
		var fields map[string]json.RawMessage
		if chunk.Usage != nil && next.Finish == "" && json.Unmarshal(next.Delta, &fields) == nil && len(fields) == 0 {
			return "", false, nil
		}

		return "", false, errStream
	}

	var d struct {
		Role, Content string
		Calls         []struct {
			Index *int
			call
		} `json:"tool_calls"`
	}
	if len(next.Delta) > 0 && json.Unmarshal(next.Delta, &d) != nil {
		return "", false, errStream
	}

	choice.Finish = next.Finish
	msg := &choice.Message

	if d.Role != "" {
		if d.Role != "assistant" {
			return "", false, errStream
		}

		msg.Role = d.Role
	}

	s.text.WriteString(d.Content)

	for _, part := range d.Calls {
		if part.Index == nil || *part.Index < 0 || *part.Index > len(msg.Calls) {
			return "", false, errStream
		}

		i := *part.Index
		if i == len(msg.Calls) {
			msg.Calls = append(msg.Calls, call{})
			s.args = append(s.args, strings.Builder{})
		}

		c := &msg.Calls[i]
		if part.ID != "" {
			if c.ID != "" && c.ID != part.ID {
				return "", false, errStream
			}

			c.ID = part.ID
		}

		if part.Type != "" {
			if part.Type != "function" {
				return "", false, errStream
			}

			c.Type = part.Type
		}

		if part.Function.Name != "" {
			if c.Function.Name != "" {
				return "", false, errStream
			}

			c.Function.Name = part.Function.Name
		}

		s.args[i].WriteString(part.Function.Arguments)
	}

	return d.Content, false, nil
}

type messagesStream struct {
	reply anthropicReply
	open  bool
	value strings.Builder
}

func (s *messagesStream) event(data []byte) (string, bool, error) {
	var e struct {
		Type    string
		Index   *int
		Message anthropicReply
		Block   anthropicBlock `json:"content_block"`
		Delta   struct {
			Type, Text string
			JSON       string `json:"partial_json"`
			Stop       string `json:"stop_reason"`
		}
		Usage json.RawMessage
		Error *providerFailure
	}
	if json.Unmarshal(data, &e) != nil {
		return "", false, errStream
	}

	r := &s.reply

	switch e.Type {
	case "ping":
		return "", false, nil
	case "error":
		if e.Error == nil {
			return "", false, errStream
		}

		r.Error = e.Error

		return "", true, nil
	case "message_start":
		if r.Role != "" || e.Message.Role != "assistant" || len(e.Message.Content) != 0 || e.Message.Stop != "" {
			return "", false, errStream
		}

		*r = e.Message

		return "", false, nil
	}

	if r.Role == "" {
		return "", false, errStream
	}

	if e.Type == "message_stop" && r.Stop != "" && !s.open {
		return "", true, nil
	}

	if r.Stop != "" {
		return "", false, errStream
	}

	n := len(r.Content)

	switch e.Type {
	case "message_delta":
		if len(e.Usage) > 0 && json.Unmarshal(e.Usage, &r.Usage) != nil {
			return "", false, errStream
		}

		if s.open || e.Delta.Stop == "" {
			return "", false, errStream
		}

		r.Stop = e.Delta.Stop
	case "content_block_start":
		if s.open || e.Index == nil || *e.Index != n {
			return "", false, errStream
		}

		s.open = true

		r.Content = append(r.Content, e.Block)
		if e.Block.Type == "text" {
			s.value.WriteString(e.Block.Text)
			return e.Block.Text, false, nil
		}
	case "content_block_delta", "content_block_stop":
		if !s.open || e.Index == nil || *e.Index != n-1 {
			return "", false, errStream
		}

		b := &r.Content[n-1]
		if e.Type == "content_block_stop" {
			if b.Type == "text" {
				b.Text = s.value.String()
			} else if b.Type == "tool_use" && s.value.Len() > 0 {
				b.Input = json.RawMessage(s.value.String())
			}

			s.value.Reset()
			s.open = false

			return "", false, nil
		}

		switch {
		case b.Type == "text" && e.Delta.Type == "text_delta":
			s.value.WriteString(e.Delta.Text)
			return e.Delta.Text, false, nil
		case b.Type == "tool_use" && e.Delta.Type == "input_json_delta":
			s.value.WriteString(e.Delta.JSON)
		case b.Type == "thinking" && (e.Delta.Type == "thinking_delta" || e.Delta.Type == "signature_delta"):
		default:
			return "", false, errStream
		}
	default:
		return "", false, errStream
	}

	return "", false, nil
}
