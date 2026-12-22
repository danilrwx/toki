// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package diag

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLabelsAreStable(t *testing.T) {
	codes := map[Code]string{
		TurnStart: "turn.start", TurnDone: "turn.done", RequestStart: "request.start",
		RequestDone: "request.done", RequestRetry: "request.retry", CheckpointDone: "checkpoint.done",
		CheckpointFailed: "checkpoint.failed", JournalCommit: "journal.commit", ToolStart: "tool.start",
		ToolDone: "tool.done", ToolSkipped: "tool.skipped", ToolRejected: "tool.rejected", SideRun: "side.done",
	}
	for code, want := range codes {
		if code.String() != want {
			t.Fatalf("code %d = %q, want %q", code, code.String(), want)
		}
	}

	if Code(255).String() == "" {
		t.Fatal("unknown event label must stay non-empty")
	}

	outcomes := map[Outcome]string{OK: "ok", Cancelled: "cancelled", Failed: "failed", Skipped: "skipped", Retried: "retried"}
	for value, want := range outcomes {
		if value.String() != want {
			t.Fatalf("outcome %q != %q", value.String(), want)
		}
	}

	modes := map[Mode]string{MainMode: "main", TextMode: "text", ToolsMode: "tools", RefreshMode: "refresh", SummaryMode: "summary", AsideMode: "aside", HandoffMode: "handoff"}
	for value, want := range modes {
		if value.String() != want {
			t.Fatalf("mode %q != %q", value.String(), want)
		}
	}

	tools := map[ToolKind]string{BashTool: "bash", MCPTool: "mcp", SearchTool: "search"}
	for value, want := range tools {
		if value.String() != want {
			t.Fatalf("tool %q != %q", value.String(), want)
		}
	}

	points := map[Point]string{BeforeTool: "before_tool", AfterTool: "after_tool", Repair: "repair"}
	for value, want := range points {
		if value.String() != want {
			t.Fatalf("point %q != %q", value.String(), want)
		}
	}

	protocols := map[Protocol]string{ChatProtocol: "chat", ResponsesProtocol: "responses", AnthropicProtocol: "anthropic"}
	for value, want := range protocols {
		if value.String() != want {
			t.Fatalf("protocol %q != %q", value.String(), want)
		}
	}
}

func TestAllWireFieldsJSON(t *testing.T) {
	e := Event{
		At: time.Date(2026, 1, 2, 3, 4, 5, 678_901_234, time.UTC), Code: RequestDone, Session: "chat-7",
		Turn: 3, Request: 8, Item: 2, Mode: ToolsMode, Outcome: Failed, Reason: RateLimitedReason,
		Tool: SearchTool, Point: Repair, Protocol: AnthropicProtocol, Tools: 5, Count: 2,
		Attempt: 3, Status: 429, Input: 120, Output: 15, Cached: 100, Elapsed: 1234 * time.Millisecond,
	}

	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Contains(data, []byte("\n")) {
		t.Fatalf("marshaled event contains newline: %s", data)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}

	want := map[string]any{
		"at": "2026-01-02T03:04:05.678901234Z", "event": "request.done", "session": "chat-7",
		"turn": 3.0, "request": 8.0, "item": 2.0, "mode": "tools", "outcome": "failed",
		"reason": "rate_limited", "tool": "search", "point": "repair", "protocol": "anthropic",
		"tools": 5.0, "count": 2.0, "attempt": 3.0, "status": 429.0,
		"input": 120.0, "output": 15.0, "cached": 100.0, "elapsed_ms": 1234.0,
	}
	if len(got) != len(want) {
		t.Fatalf("field count %d != %d: %v", len(got), len(want), got)
	}

	for key, value := range want {
		if got[key] != value {
			t.Fatalf("%s = %v, want %v", key, got[key], value)
		}
	}

	if Line(e) == "" || Format(e) != Line(e) {
		t.Fatal("Line and Format must match")
	}
}

func TestEmptyEventOmitsZeroFields(t *testing.T) {
	var got map[string]any
	if err := json.Unmarshal([]byte(Line(Event{Code: TurnStart})), &got); err != nil {
		t.Fatal(err)
	}

	if len(got) != 1 || got["event"] != "turn.start" {
		t.Fatalf("unexpected zero-field payload: %v", got)
	}
}

type failingOnceWriter struct {
	mu     sync.Mutex
	writes int
	buf    bytes.Buffer
}

func (w *failingOnceWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.writes++
	if w.writes == 1 {
		return 0, errors.New("disk full")
	}

	return w.buf.Write(p)
}

func TestWriterSurvivesWriteFailureAndIsConcurrent(t *testing.T) {
	var buf bytes.Buffer

	w := NewWriter(&buf)
	w.Write(Event{Code: TurnStart})
	w.Write(Event{Code: TurnDone, Outcome: OK})

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], `"outcome":"ok"`) {
		t.Fatal(lines)
	}

	f := &failingOnceWriter{}
	fw := NewWriter(f)
	fw.Write(Event{Code: ToolStart})
	fw.Write(Event{Code: ToolDone})

	if strings.Count(f.buf.String(), "\n") != 1 {
		t.Fatalf("writer did not continue after failure: %q", f.buf.String())
	}

	var out bytes.Buffer

	cw := NewWriter(&out)

	const workers, each = 16, 50

	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()

			for j := range each {
				cw.Write(Event{Code: ToolStart, Turn: worker, Request: j})
			}
		}(i)
	}

	wg.Wait()

	got := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(got) != workers*each {
		t.Fatalf("got %d lines, want %d", len(got), workers*each)
	}

	for _, line := range got {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("corrupted line %q: %v", line, err)
		}
	}
}

func TestFileLogRotationBoundaryAndLifecycle(t *testing.T) {
	root := t.TempDir()
	if !Available {
		if OpenFileLog(root) != nil {
			t.Fatal("diagnostics must be compiled out")
		}

		return
	}

	dir := filepath.Join(root, "toki")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, "diag.jsonl")

	l := &FileLog{path: path, max: 180}
	if !l.open() {
		t.Fatal("open failed")
	}

	for i := range 20 {
		l.Write(Event{Code: ToolStart, Turn: i})
	}

	l.Close()
	// Close is idempotent and Write after Close is ignored.
	l.Close()
	l.Write(Event{Code: ToolDone})

	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	old, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal("previous file missing", err)
	}

	if len(current) > int(l.max) || len(old) == 0 {
		t.Fatalf("rotation bounds: current=%d old=%d max=%d", len(current), len(old), l.max)
	}

	for _, line := range strings.Split(strings.TrimSpace(string(current)), "\n") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("invalid current JSONL %q: %v", line, err)
		}
	}
}

func TestFileLogDoesNotFailApplicationOnBadPaths(t *testing.T) {
	root := t.TempDir()

	file := filepath.Join(root, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if l := OpenFileLog(file); l != nil {
		t.Fatal("opened log under a regular file")
	}

	dir := filepath.Join(root, "toki")
	if err := os.MkdirAll(filepath.Join(dir, "diag.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}

	if l := OpenFileLog(root); l != nil {
		t.Fatal("opened a directory as the log file")
	}
}

func TestFileLogConcurrentWrites(t *testing.T) {
	if !Available {
		t.Skip("file logger is compiled out")
	}

	l := OpenFileLog(t.TempDir())
	if l == nil {
		t.Fatal("open failed")
	}
	defer l.Close()

	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()

			for j := range 30 {
				l.Write(Event{Code: RequestStart, Turn: worker, Request: j})
			}
		}(i)
	}

	wg.Wait()

	data, err := os.ReadFile(l.Path())
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 360 {
		t.Fatalf("got %d lines, want 360", len(lines))
	}

	for _, line := range lines {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("bad line %q: %v", line, err)
		}
	}
}

func TestRecorderBoundsAndNilSafety(t *testing.T) {
	var nilRecorder *Recorder
	if nilRecorder.Events() != nil || nilRecorder.Lines(3) != nil {
		t.Fatal("nil recorder returned data")
	}

	r := NewRecorder(2)
	for _, code := range []Code{TurnStart, ToolStart, ToolDone} {
		r.Add(Event{Code: code})
	}

	if got := r.Events(); len(got) != 2 || got[0].Code != ToolStart || got[1].Code != ToolDone {
		t.Fatal(got)
	}

	if lines := r.Lines(0); len(lines) != 2 {
		t.Fatal(lines)
	}

	if lines := r.Lines(99); len(lines) != 2 {
		t.Fatal(lines)
	}

	if lines := r.Lines(1); len(lines) != 1 || !strings.Contains(lines[0], "tool.done") {
		t.Fatal(lines)
	}

	defaulted := NewRecorder(0)
	if defaulted.limit != 200 {
		t.Fatal(defaulted.limit)
	}
}

func TestJSONLIsQueryableWithJQ(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is not installed")
	}

	path := filepath.Join(t.TempDir(), "diag.jsonl")
	events := []Event{
		{Code: RequestDone, Turn: 1, Outcome: Failed, Reason: RateLimitedReason},
		{Code: ToolDone, Turn: 1, Tool: BashTool, Outcome: Failed, Reason: ToolFailedReason},
		{Code: CheckpointFailed, Turn: 1, Outcome: Failed, Reason: InternalReason},
		{Code: ToolSkipped, Turn: 1, Outcome: Skipped, Reason: CheckpointReason},
		{Code: TurnDone, Turn: 1, Outcome: Failed, Reason: InternalReason},
		{Code: TurnDone, Turn: 2, Outcome: OK},
	}

	var b strings.Builder
	for _, e := range events {
		b.WriteString(Line(e))
		b.WriteByte('\n')
	}

	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("jq", "-r", "select(.event == \"tool.done\" and .outcome == \"failed\") | .reason", path)

	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}

	if strings.TrimSpace(string(out)) != "tool_failed" {
		t.Fatalf("jq output = %q", out)
	}

	cmd = exec.Command("jq", "-s", "map(select(.outcome == \"cancelled\" or .reason == \"checkpoint\")) | length", path)

	out, err = cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != "1" {
		t.Fatalf("jq checkpoint count = %q, %v", out, err)
	}
	// Invalid JSON must be rightfully detectable by jq; every emitted line must parse.
	cmd = exec.Command("jq", "-s", "length", path)

	out, err = cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != "6" {
		t.Fatalf("jq parsed %q, %v", out, err)
	}
}

func TestReasonLabelsAreStable(t *testing.T) {
	reasons := map[Reason]string{
		CancelReason: "cancelled", TimeoutReason: "timeout", ContextFullReason: "context_full",
		ContextSuspectedReason: "context_suspected", ExtendedDisabledReason: "extended_disabled",
		RateLimitedReason: "rate_limited", LoginRequiredReason: "login_required",
		RetentionRejectedReason: "retention_rejected", KeepaliveRejectedReason: "keepalive_rejected",
		SummaryTooLargeReason: "summary_too_large", ModelChangedReason: "model_changed",
		TransportReason: "transport", HTTPReason: "http", StreamReason: "stream",
		RejectedReason: "rejected", ArgumentsReason: "arguments", RemoteReason: "remote",
		BatchLimitReason: "batch_limit", FinalToolsReason: "final_tools", SteeringReason: "steering",
		CheckpointReason: "checkpoint", ToolFailedReason: "tool_failed", InternalReason: "internal",
	}
	for value, want := range reasons {
		if value.String() != want {
			t.Fatalf("reason %d = %q, want %q", value, value.String(), want)
		}
	}

	if Reason(255).String() != "" || NoReason.String() != "" {
		t.Fatal("unknown/no reason must be empty")
	}

	if Code(255).String() != "unknown" || Outcome(255).String() != "" || Mode(255).String() != "" ||
		ToolKind(255).String() != "" || Point(255).String() != "" || Protocol(255).String() != "" {
		t.Fatal("unknown value labels changed")
	}
}

func TestFileLogOpensOversizedExistingFileAndNilSafety(t *testing.T) {
	if !Available {
		t.Skip("file logger is compiled out")
	}

	root := t.TempDir()

	dir := filepath.Join(root, "toki")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, "diag.jsonl")

	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	// Sparse file simulates a log that reached the active size limit.
	if err := f.Truncate(DefaultMaxBytes); err != nil {
		t.Fatal(err)
	}

	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	l := OpenFileLog(root)
	if l == nil {
		t.Fatal("failed to rotate oversized existing log")
	}
	defer l.Close()

	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatal("oversized existing log was not moved", err)
	}

	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		t.Fatalf("new active log not empty: %v %v", info, err)
	}

	l.Write(Event{Code: TurnStart})

	data, err := os.ReadFile(path)
	if err != nil || strings.TrimSpace(string(data)) == "" {
		t.Fatal("new log did not receive events", err)
	}

	var nilLog *FileLog
	nilLog.Write(Event{Code: TurnStart})
	nilLog.Close()

	if nilLog.Path() != "" {
		t.Fatal("nil log path")
	}

	if NewWriter(nil).Write(Event{Code: TurnStart}); false {
		t.Fatal("unreachable")
	}

	(&Writer{}).Write(Event{Code: TurnStart})

	if OpenFileLog("") != nil {
		t.Fatal("empty cache root opened a log")
	}
}

func TestFileLogWriteFailureAndRotateOpenFailure(t *testing.T) {
	if !Available {
		t.Skip("file logger is compiled out")
	}

	// A closed descriptor makes WriteString fail; the logger must return quietly.
	root := t.TempDir()

	l := OpenFileLog(root)
	if l == nil {
		t.Fatal("open failed")
	}

	if err := l.f.Close(); err != nil {
		t.Fatal(err)
	}

	l.Write(Event{Code: ToolStart})
	l.Close()

	// If rotation cannot reopen the file, Write drops the record and leaves f nil.
	sub := t.TempDir()

	dir := filepath.Join(sub, "toki")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, "diag.jsonl")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	manual := &FileLog{path: path, max: 10}
	if !manual.open() {
		t.Fatal("manual open failed")
	}

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}

	manual.Write(Event{Code: ToolStart, Turn: 1})

	if manual.f != nil {
		t.Fatal("file handle left open after failed rotation")
	}

	manual.Close()

	// /dev/full returns ENOSPC on write rather than closing the descriptor.
	if _, err := os.Stat("/dev/full"); err == nil {
		full := &FileLog{path: "/dev/full"}
		if !full.open() {
			t.Fatal("cannot open /dev/full for write failure test")
		}

		full.Write(Event{Code: ToolDone})
		full.Close()
	}
}
