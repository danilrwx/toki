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
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// Journal records include local metadata. Protocol adapters select only wire fields.
type message struct {
	ImageRef      int               `json:"local_image_ref,omitempty"`
	ChildEvents   []int             `json:"local_child_events,omitempty"`
	Finished      *ToolFinished     `json:"local_tool,omitempty"`
	At            time.Time         `json:"local_at,omitzero"`
	RequestUsage  []Usage           `json:"local_request_usage,omitempty"`
	LocalBash     bool              `json:"local_bash,omitempty"`
	fileDiff      bool              // Only on the derived request history.
	OriginalBytes *int              `json:"local_original_bytes,omitempty"`
	ReplayOrigin  string            `json:"replay_origin,omitempty"`
	Reply         *ReplyStats       `json:"local_reply_stats,omitempty"`
	MCPOK         bool              `json:"mcp_ok,omitempty"`
	BashOK        bool              `json:"bash_ok,omitempty"`
	Images        []string          `json:"images,omitempty"`
	Items         []json.RawMessage `json:"response_items,omitempty"`
	Command       string            `json:"-"`
	Role          string            `json:"role"`
	Content       string            `json:"content"`
	Calls         []call            `json:"tool_calls,omitempty"`
	CallID        string            `json:"tool_call_id,omitempty"`
}

type call struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func (s *Session) MessageCount() int { return len(s.Messages) }

// PromptTime is zero for entries recorded before local timestamps.
func (s *Session) PromptTime(index int) time.Time {
	if index < 0 || index >= len(s.Messages) || s.Messages[index].Role != "user" {
		return time.Time{}
	}

	return s.Messages[index].At
}

// Inputs and transcript entries expose no mutable journal or wire data.
func (s *Session) Input(index int) (Input, bool) {
	if index < 0 || index >= len(s.Messages) || s.Messages[index].Role != "user" || s.Messages[index].LocalBash {
		return Input{}, false
	}

	m := s.Messages[index]

	return Input{Text: m.Content, Images: slices.Clone(m.Images)}, true
}

type EntryKind uint8

const (
	UserEntry EntryKind = iota
	AnswerEntry
	CommandEntry
	FailureEntry
	ShellEntry
	ResultEntry
	ModelEntry
)

type Entry struct {
	Finished  *ToolFinished
	Reply     *ReplyStats
	RanTool   bool
	Kind      EntryKind
	Text      string
	Arguments string
	Images    []string
}

// Failure is local display metadata anchored after a journal entry. Neither
// the diagnostic nor the execution warning is part of the model projection.
type Failure struct {
	RetryOrigin string `json:"retry_origin,omitempty"`
	AnswerOnly  bool   `json:"answer_only,omitempty"`
	Order       int    `json:"order,omitempty"`
	After       int    `json:"after"`
	Text        string `json:"text"`
	RanTool     bool   `json:"ran_tool,omitempty"`
	Interrupted bool   `json:"interrupted,omitempty"`
}

type ModelChange struct {
	Order int    `json:"order,omitempty"`
	After int    `json:"after"`
	Alias string `json:"alias"`
}

func (s *Session) HasTranscript() bool { return s.HasTurns() || len(s.Failures) > 0 }

func (m message) entry() (Entry, bool) {
	switch {
	case m.LocalBash:
		return Entry{Kind: ShellEntry, Text: m.Content}, true
	case m.Role == "user":
		return Entry{Kind: UserEntry, Text: m.Content, Images: slices.Clone(m.Images)}, true
	case m.Role == "assistant" && m.Content != "":
		e := Entry{Kind: AnswerEntry, Text: m.Content}
		if m.Reply != nil {
			value := *m.Reply
			e.Reply = &value
		}

		return e, true
	case m.Role == "tool" && m.Command != "":
		return Entry{Kind: CommandEntry, Text: m.Command}, true
	default:
		return Entry{}, false
	}
}

// Merge display events sharing the same journal position in recorded order.
// Entries from old versions have Order == 0 and retain their legacy ordering.
func (s *Session) Transcript(yield func(Entry) bool) {
	s.WalkTranscript(false, yield)
}

func (s *Session) WalkTranscript(results bool, yield func(Entry) bool) {
	pending, changes := s.Failures, s.ModelChanges
	arguments := make(map[string]string)

	for index, m := range s.Messages {
		after := index + 1

		for _, call := range m.Calls {
			arguments[call.ID] = call.Function.Arguments
		}

		interrupted := false

		for _, f := range pending {
			if f.After > after {
				break
			}

			if f.After == after && f.Interrupted {
				interrupted = true
				break
			}
		}

		if e, ok := m.entry(); ok && !interrupted && !yield(e) {
			return
		}

		if results && m.Role == "tool" && !interrupted {
			result := Entry{Kind: ResultEntry, Text: m.Content, Arguments: arguments[m.CallID]}
			delete(arguments, m.CallID)

			if m.Finished != nil {
				done := *m.Finished
				result.Finished = &done
			}

			if !yield(result) {
				return
			}
		}

		for {
			hasFailure := len(pending) > 0 && pending[0].After <= after

			hasChange := len(changes) > 0 && changes[0].After <= after
			if !hasFailure && !hasChange {
				break
			}

			if hasFailure && (!hasChange || pending[0].After < changes[0].After || pending[0].After == changes[0].After && pending[0].Order <= changes[0].Order) {
				f := pending[0]
				pending = pending[1:]

				if !yield(Entry{Kind: FailureEntry, Text: f.Text, RanTool: f.RanTool}) {
					return
				}
			} else {
				change := changes[0]
				changes = changes[1:]

				if !yield(Entry{Kind: ModelEntry, Text: change.Alias}) {
					return
				}
			}
		}
	}
}

func (s *Session) eventOrder() int {
	n := 0
	if len(s.Failures) > 0 {
		n = s.Failures[len(s.Failures)-1].Order
	}

	if len(s.ModelChanges) > 0 {
		n = max(n, s.ModelChanges[len(s.ModelChanges)-1].Order)
	}

	return n + 1
}

func (s *Session) appendFailure(f Failure) {
	f.After = len(s.Messages)
	f.Order = s.eventOrder()
	s.Failures = append(s.Failures, f)
}

// LastAnswer omits synthetic interruption markers and tool-only messages.
func (s *Session) LastAnswer() string {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		m := s.Messages[i]
		if m.Role == "assistant" && strings.TrimSpace(m.Content) != "" && m.Content != interruptedReply {
			return m.Content
		}
	}

	return ""
}

func (s *Session) noteFailure(scope string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}

	s.appendFailure(Failure{Text: scope + safeFailure(err)})
}

func (s *Session) LastReplyStats() (ReplyStats, bool) {
	if len(s.Messages) > 0 {
		if reply := s.Messages[len(s.Messages)-1].Reply; reply != nil {
			return *reply, true
		}
	}

	return ReplyStats{}, false
}

func (s *Session) Last() (string, string) {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		if s.Messages[i].Role == "user" {
			return s.Messages[i].Content, s.Messages[len(s.Messages)-1].Content
		}
	}

	return "", ""
}

// ReplyUsage visits completed turns newest first. Historical replies may
// contain only aggregate counters and the last request.
func (s *Session) ReplyUsage(yield func(ReplyStats, []Usage) bool) {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		m := s.Messages[i]
		if m.Reply != nil && !yield(*m.Reply, slices.Clone(m.RequestUsage)) {
			return
		}
	}
}

// ToolRecord is an idle, read-only view of a completed call. No arguments
// from skipped or incomplete calls are treated as executed commands.
type ToolRecord struct {
	Name, Command, Output string
	Finished              *ToolFinished
}

func (s *Session) ToolRecords() []ToolRecord {
	var records []ToolRecord

	for i := len(s.Messages) - 1; i >= 0; i-- {
		m := s.Messages[i]
		if m.Role != "tool" || (m.Finished == nil && m.Command == "" && m.OriginalBytes == nil) {
			continue
		}

		name := "MCP"
		if m.Finished != nil {
			name = m.Finished.Name
		} else if m.Command != "" {
			name = "bash"
		}

		records = append(records, ToolRecord{Name: name, Command: m.Command, Output: m.Content, Finished: m.Finished})
	}

	return records
}
