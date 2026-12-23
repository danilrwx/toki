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
	"strings"
	"testing"
)

func TestRequestHistory(t *testing.T) {
	text := "exit 0\n" + strings.Repeat("sample\n", 200)
	result := message{Role: "tool", BashOK: true, CallID: "first", Command: "cat file", Content: text}
	repeat := result
	repeat.CallID = "next"
	changed := result
	changed.Content += "changed"
	failed := result
	failed.BashOK = false
	failed.Content = "exit 1\n" + text
	raw := result
	raw.Command += " # raw"
	other := result
	other.Command = "cat other"
	mcp := result
	mcp.Command = ""
	short := result
	short.Content = "exit 0\nok"
	messages := []message{result, repeat, changed, result, failed, failed, result, other, raw, raw, mcp, mcp, short, short}

	history := requestHistory(messages)
	for i, m := range history {
		if i == 1 {
			if m.CallID != "next" || !strings.Contains(m.Content, "identical") || messages[i].Content != text {
				t.Fatal("wrong result or modified journal")
			}
		} else if m.Content != messages[i].Content {
			t.Fatalf("unexpected abbreviation at %d", i)
		}
	}
}

func TestRepeatPrefixAfterResume(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)

	model := Model{ID: "test", URL: "https://example.test"}
	open := func(resume bool) *Agent {
		t.Helper()

		s, err := OpenSessionAt(home, ".", resume)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(s.Close)

		a, err := s.Start(model, "test", nil, "")
		if err != nil {
			t.Fatal(err)
		}

		return a
	}
	a := open(false)
	s := a.session
	s.Messages = append(s.Messages, message{Role: "user", Content: "check"})

	var c call

	c.ID, c.Type, c.Function.Name, c.Function.Arguments = "id", "function", "bash", `{"command":"cat file"}`
	text := "exit 0\n" + strings.Repeat("x", 2048)
	add := func() {
		s.Messages = append(s.Messages, message{Role: "assistant", Calls: []call{c}}, message{Role: "tool", BashOK: true, Command: "cat file", CallID: c.ID, Content: text, OriginalBytes: new(len(text) + 200)})
	}
	add()

	first := a.context("")

	add()

	s.Messages = append(s.Messages, message{Role: "assistant", Content: "done"})
	if err := s.saveTurn(); err != nil {
		t.Fatal(err)
	}

	before := a.context("")

	s.Close()

	resumed := open(true)

	stats := resumed.ContextStats()
	if stats.MeasuredResults != 2 || stats.FilteredResults != 2 || stats.Repeats != 1 || stats.OriginalBytes != 2*(len(text)+200) || stats.ProjectedBytes != stats.Tools || stats.ProjectedBytes+stats.SavedBytes+400 != stats.OriginalBytes {
		t.Fatal(stats)
	}

	after := resumed.context("")
	if !strings.Contains(after[len(after)-2].Content, "identical") || resumed.session.Messages[len(after)-2].Content != text {
		t.Fatal("lost result on resume")
	}

	for _, body := range []func([]message) map[string]any{a.model.chatBody, a.model.responsesBody} {
		wire := func(msgs []message) string {
			b, err := json.Marshal(body(msgs))
			if err != nil {
				t.Fatal(err)
			}

			return string(b)
		}
		if strings.Contains(wire(after), "local_original_bytes") || wire(first) != wire(after[:len(first)]) || wire(before) != wire(after) {
			t.Fatal("unstable prefix")
		}
	}
}

func TestContextStats(t *testing.T) {
	a := New(Model{Responses: true}, nil, "")
	tool := message{Role: "tool", BashOK: true, Command: "cat data", Content: "exit 0\n" + strings.Repeat("x", 2048)}
	reason := json.RawMessage(`{"type":"reasoning","encrypted_content":"fixture"}`)
	a.session.Messages = append(a.session.Messages, message{Role: "user", Content: "hi", Images: []string{"url"}}, message{Role: "assistant", Content: "ok", Items: []json.RawMessage{reason}}, tool, tool)

	stats := a.ContextStats()
	if stats.Assistant != 2 || stats.User != 2 || stats.Images != 3 || stats.Attachments != 1 || stats.Reasoning != len(reason) || stats.Repeats != 1 || stats.Results != 2 || stats.Tools+stats.SavedBytes != 2*len(tool.Content) {
		t.Fatal(stats)
	}

	if a.session.Messages[4].Content != tool.Content {
		t.Fatal("modified journal")
	}
}

func TestRepeatHintOutcome(t *testing.T) {
	a := New(Model{}, nil, "")
	text := "exit 0\n" + strings.Repeat("x", 2048)
	tool := func(content string) message {
		return message{Role: "tool", BashOK: true, Command: "cat file", Content: content}
	}

	// A repeat the model then acted on: the hint changed nothing and the same
	// command still ran again with the same output.
	a.session.Messages = append(a.session.Messages, tool(text), tool(text), tool(text))

	if stats := a.ContextStats(); stats.Repeats != 2 || stats.RepeatMisses != 1 {
		t.Fatal(stats)
	}

	// A repeat followed by a different command is not a miss: the hint worked.
	b := New(Model{}, nil, "")
	other := tool(text)
	other.Command = "cat another"
	b.session.Messages = append(b.session.Messages, tool(text), tool(text), other)

	if stats := b.ContextStats(); stats.Repeats != 1 || stats.RepeatMisses != 0 {
		t.Fatal(stats)
	}

	// The final repeat has no later run yet, so it cannot be a miss.
	c := New(Model{}, nil, "")
	c.session.Messages = append(c.session.Messages, tool(text), tool(text))

	if stats := c.ContextStats(); stats.Repeats != 1 || stats.RepeatMisses != 0 {
		t.Fatal(stats)
	}
}

func TestContextSizeIncludesTail(t *testing.T) {
	a := New(Model{ID: "first"}, nil, "")
	cached := 9900
	a.record(completion{promptTokens: 10000, completionTokens: 200, measured: true, cached: &cached})

	if n, estimate := a.ContextSize(); n != 10200 || estimate {
		t.Fatal(n, estimate)
	}

	a.projectContext([]message{{Content: "тест"}, {Content: "tool", Images: []string{"image"}}})

	if n, estimate := a.ContextSize(); n != 11402 || !estimate {
		t.Fatal(n, estimate)
	}

	a.record(completion{promptTokens: 11000, completionTokens: 10, measured: true})

	if n, estimate := a.ContextSize(); n != 11010 || estimate {
		t.Fatal(n, estimate)
	}

	if err := a.SwitchModel("second", Model{ID: "second"}); err != nil {
		t.Fatal(err)
	}

	if n, estimate := a.ContextSize(); n != 11010 || !estimate {
		t.Fatal(n, estimate)
	}
}

func TestLastRequestDistinctFromTurnAndSession(t *testing.T) {
	a := New(Model{}, nil, "")
	a.record(completion{promptTokens: 1000, completionTokens: 20, measured: true, cached: new(500)})
	a.record(completion{promptTokens: 1200, completionTokens: 7, measured: true, cached: new(1100)})

	s := a.Stats()
	if s.Request.Input != 1200 || s.Request.Output != 7 || s.Request.Cached != 1100 || s.Turn.Input != 2200 || s.Turn.Output != 27 || s.Turn.Cached != 1600 || s.Turn != s.Total {
		t.Fatal(s)
	}

	a.resetUsage()

	if next := a.Stats(); next.Request.Requests != 0 || next.Turn.Requests != 0 || next.Total != s.Total {
		t.Fatal(next)
	}
}

func TestPortableReplayDoesNotReuseAnotherModelsItems(t *testing.T) {
	a := New(Model{ID: "a", Provider: "fixture", URL: "https://fixture.invalid", Responses: true}, nil, "")
	first := a.config()
	m := message{Role: "assistant", Content: "visible", Items: []json.RawMessage{json.RawMessage(`{"type":"reasoning","encrypted_content":"fixture"}`)}, ReplayOrigin: a.replayOrigin()}
	a.session.Messages = append(a.session.Messages, m)
	other := first

	other.ID = "b"
	if err := a.SwitchModel("b", other); err != nil {
		t.Fatal(err)
	}

	if got := a.portableHistory(a.session.Messages)[1]; got.Content != "visible" || len(got.Items) != 0 {
		t.Fatal("wrong projection", got)
	}

	if err := a.SwitchModel("a", first); err != nil {
		t.Fatal(err)
	}

	if got := a.portableHistory(a.session.Messages)[1]; len(got.Items) != 1 {
		t.Fatal("original replay lost")
	}

	remapped := first

	remapped.URL = "https://other.invalid"
	if !a.NeedsConnectionApproval(remapped) || a.SwitchModel("a", remapped) == nil {
		t.Fatal("changed endpoint inherited approval")
	}
}

func TestPartialContextUsage(t *testing.T) {
	for _, tc := range []struct {
		input, output *int
		want          int
	}{{new(1000), nil, 1100}, {nil, new(12), 212}, {nil, new(0), 200}, {nil, nil, 300}} {
		a := New(Model{}, nil, "")
		a.projected = 200
		r := completion{message: message{Content: strings.Repeat("w", 400)}}
		r.setUsage(tc.input, tc.output, nil)
		a.record(r)

		if got, estimated := a.ContextSize(); got != tc.want || !estimated || a.Usage().Complete || a.Usage().Output != r.completionTokens {
			t.Fatal(got, estimated, a.Usage())
		}
	}
}
