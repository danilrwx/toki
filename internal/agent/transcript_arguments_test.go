// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import "testing"

func TestWalkTranscriptRestoresExecutedToolArguments(t *testing.T) {
	var first, skipped call

	first.ID, first.Function.Arguments = "first", `{"query":"hello"}`
	skipped.ID, skipped.Function.Arguments = "skipped", `{"query":"not run"}`
	s := &Session{Messages: []message{
		{Role: "assistant", Calls: []call{first, skipped}},
		{Role: "tool", CallID: "first", Finished: &ToolFinished{Name: "mcp__test__read"}},
	}}

	var results []Entry

	s.WalkTranscript(true, func(e Entry) bool {
		if e.Kind == ResultEntry {
			results = append(results, e)
		}

		return true
	})

	if len(results) != 1 || results[0].Arguments != first.Function.Arguments {
		t.Fatalf("results: %#v", results)
	}
}
