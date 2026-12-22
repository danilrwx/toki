// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package diag

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJSONLStableSchema(t *testing.T) {
	e := Event{
		At:   time.Date(2026, 12, 21, 10, 20, 30, 123_000_000, time.FixedZone("x", 3*3600)),
		Code: ToolDone, Session: "chat-1", Turn: 2, Request: 4, Item: 1, Mode: MainMode,
		Outcome: Failed, Reason: ToolFailedReason, Tool: BashTool, Elapsed: 1500 * time.Millisecond,
	}

	var obj map[string]any
	if err := json.Unmarshal([]byte(Line(e)), &obj); err != nil {
		t.Fatal(err)
	}

	want := map[string]any{
		"at": "2026-12-21T07:20:30.123Z", "event": "tool.done", "session": "chat-1",
		"turn": 2.0, "request": 4.0, "item": 1.0, "mode": "main", "outcome": "failed",
		"reason": "tool_failed", "tool": "bash", "elapsed_ms": 1500.0,
	}
	if len(obj) != len(want) {
		t.Fatalf("unexpected fields: %v", obj)
	}

	for k, v := range want {
		if obj[k] != v {
			t.Fatalf("%s = %v, want %v", k, obj[k], v)
		}
	}
}

func TestJSONLNeverEmitsText(t *testing.T) {
	// Only closed fields exist on Event. This guard fails if a free-form field
	// is added without updating the privacy contract and tests.
	e := Event{Code: TurnDone, Outcome: OK, Reason: ToolFailedReason}

	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}

	for _, forbidden := range []string{"prompt", "command", "output", "message", "error", "token", "secret", "url"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("diagnostic record exposes %q: %s", forbidden, data)
		}
	}
}

func TestFileLogJSONLAndBoundedRotation(t *testing.T) {
	root := t.TempDir()
	if !Available {
		if l := OpenFileLog(root); l != nil {
			t.Fatal("release build opened a diagnostic file")
		}

		if _, err := os.Stat(filepath.Join(root, "toki")); !os.IsNotExist(err) {
			t.Fatal("release build created a diagnostic directory")
		}

		return
	}

	l := OpenFileLog(root)
	if l == nil {
		t.Fatal("debug build did not open the log")
	}
	defer l.Close()

	for i := range 300 {
		l.Write(Event{At: time.Now(), Code: ToolStart, Turn: i + 1, Tool: BashTool})
	}

	data, err := os.ReadFile(l.Path())
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 {
		t.Fatal("empty diagnostic log")
	}

	for _, line := range lines {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil || obj["event"] != "tool.start" {
			t.Fatalf("invalid JSONL: %q %v", line, err)
		}
	}
	// Bound the file by writing past the active limit.
	l.size = l.max - 1
	l.Write(Event{Code: TurnDone})

	if _, err := os.Stat(l.Path() + ".1"); err != nil {
		t.Fatal("old log was not rotated", err)
	}
}

func TestRecorderTail(t *testing.T) {
	r := NewRecorder(2)
	for _, code := range []Code{TurnStart, ToolStart, ToolDone} {
		r.Add(Event{Code: code})
	}

	lines := r.Lines(2)
	if len(lines) != 2 || !strings.Contains(lines[0], `"event":"tool.start"`) || !strings.Contains(lines[1], `"event":"tool.done"`) {
		t.Fatal(lines)
	}
}
