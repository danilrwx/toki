// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

// Package diag carries typed diagnostic events in a stable JSONL schema.
// Events contain fixed labels, counters and durations only. They never contain
// prompts, commands, model replies, HTTP bodies, credentials or server text.
package diag

import (
	"encoding/json"
	"sync"
	"time"
)

type Code uint8

const (
	TurnStart Code = iota + 1
	TurnDone
	RequestStart
	RequestDone
	RequestRetry
	CheckpointDone
	CheckpointFailed
	JournalCommit
	ToolStart
	ToolDone
	ToolSkipped
	ToolRejected
	SideRun
	ToolPrepareStart
	ToolPrepareDone
	CheckpointStart
)

func (c Code) String() string {
	switch c {
	case TurnStart:
		return "turn.start"
	case TurnDone:
		return "turn.done"
	case RequestStart:
		return "request.start"
	case RequestDone:
		return "request.done"
	case RequestRetry:
		return "request.retry"
	case CheckpointStart:
		return "checkpoint.start"
	case CheckpointDone:
		return "checkpoint.done"
	case CheckpointFailed:
		return "checkpoint.failed"
	case JournalCommit:
		return "journal.commit"
	case ToolPrepareStart:
		return "tool.prepare.start"
	case ToolPrepareDone:
		return "tool.prepare.done"
	case ToolStart:
		return "tool.start"
	case ToolDone:
		return "tool.done"
	case ToolSkipped:
		return "tool.skipped"
	case ToolRejected:
		return "tool.rejected"
	case SideRun:
		return "side.done"
	}

	return "unknown"
}

type Outcome uint8

const (
	None Outcome = iota
	OK
	Cancelled
	Failed
	Skipped
	Retried
)

func (o Outcome) String() string {
	switch o {
	case OK:
		return "ok"
	case Cancelled:
		return "cancelled"
	case Failed:
		return "failed"
	case Skipped:
		return "skipped"
	case Retried:
		return "retried"
	}

	return ""
}

type Mode uint8

const (
	NoMode Mode = iota
	MainMode
	TextMode
	ToolsMode
	RefreshMode
	SummaryMode
	AsideMode
	HandoffMode
)

func (m Mode) String() string {
	switch m {
	case MainMode:
		return "main"
	case TextMode:
		return "text"
	case ToolsMode:
		return "tools"
	case RefreshMode:
		return "refresh"
	case SummaryMode:
		return "summary"
	case AsideMode:
		return "aside"
	case HandoffMode:
		return "handoff"
	}

	return ""
}

type ToolKind uint8

const (
	NoTool ToolKind = iota
	BashTool
	MCPTool
	SearchTool
)

func (t ToolKind) String() string {
	switch t {
	case BashTool:
		return "bash"
	case MCPTool:
		return "mcp"
	case SearchTool:
		return "search"
	}

	return ""
}

type Point uint8

const (
	NoPoint Point = iota
	BeforeTool
	AfterTool
	Repair
)

func (p Point) String() string {
	switch p {
	case BeforeTool:
		return "before_tool"
	case AfterTool:
		return "after_tool"
	case Repair:
		return "repair"
	}

	return ""
}

type Protocol uint8

const (
	NoProtocol Protocol = iota
	ChatProtocol
	ResponsesProtocol
	AnthropicProtocol
)

func (p Protocol) String() string {
	switch p {
	case ChatProtocol:
		return "chat"
	case ResponsesProtocol:
		return "responses"
	case AnthropicProtocol:
		return "anthropic"
	}

	return ""
}

// Reason is a bounded classification. Raw error strings belong nowhere in an Event.
type Reason uint8

const (
	NoReason Reason = iota
	CancelReason
	TimeoutReason
	ContextFullReason
	ContextSuspectedReason
	ExtendedDisabledReason
	RateLimitedReason
	LoginRequiredReason
	RetentionRejectedReason
	KeepaliveRejectedReason
	SummaryTooLargeReason
	ModelChangedReason
	TransportReason
	HTTPReason
	StreamReason
	RejectedReason
	ArgumentsReason
	RemoteReason
	BatchLimitReason
	FinalToolsReason
	SteeringReason
	CheckpointReason
	ToolFailedReason
	InternalReason
)

func (r Reason) String() string {
	switch r {
	case CancelReason:
		return "cancelled"
	case TimeoutReason:
		return "timeout"
	case ContextFullReason:
		return "context_full"
	case ContextSuspectedReason:
		return "context_suspected"
	case ExtendedDisabledReason:
		return "extended_disabled"
	case RateLimitedReason:
		return "rate_limited"
	case LoginRequiredReason:
		return "login_required"
	case RetentionRejectedReason:
		return "retention_rejected"
	case KeepaliveRejectedReason:
		return "keepalive_rejected"
	case SummaryTooLargeReason:
		return "summary_too_large"
	case ModelChangedReason:
		return "model_changed"
	case TransportReason:
		return "transport"
	case HTTPReason:
		return "http"
	case StreamReason:
		return "stream"
	case RejectedReason:
		return "rejected"
	case ArgumentsReason:
		return "arguments"
	case RemoteReason:
		return "remote"
	case BatchLimitReason:
		return "batch_limit"
	case FinalToolsReason:
		return "final_tools"
	case SteeringReason:
		return "steering"
	case CheckpointReason:
		return "checkpoint"
	case ToolFailedReason:
		return "tool_failed"
	case InternalReason:
		return "internal"
	}

	return ""
}

// Event is deliberately a closed record. Adding free-form fields would make
// accidental leakage of prompts, commands or credentials too easy.
type Event struct {
	At       time.Time
	Code     Code
	Session  string
	Turn     int
	Request  int
	Item     int
	Mode     Mode
	Outcome  Outcome
	Reason   Reason
	Tool     ToolKind
	Point    Point
	Protocol Protocol
	Tools    int
	Count    int
	Attempt  int
	Status   int
	Input    int
	Output   int
	Cached   int
	Elapsed  time.Duration
}

type Observer func(Event)

// wireEvent fixes JSON field names. Keep them lowercase and stable: agents
// query logs with jq using these exact keys.
type wireEvent struct {
	At        string `json:"at,omitempty"`
	Event     string `json:"event"`
	Session   string `json:"session,omitempty"`
	Turn      int    `json:"turn,omitempty"`
	Request   int    `json:"request,omitempty"`
	Item      int    `json:"item,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Outcome   string `json:"outcome,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Tool      string `json:"tool,omitempty"`
	Point     string `json:"point,omitempty"`
	Protocol  string `json:"protocol,omitempty"`
	Tools     int    `json:"tools,omitempty"`
	Count     int    `json:"count,omitempty"`
	Attempt   int    `json:"attempt,omitempty"`
	Status    int    `json:"status,omitempty"`
	Input     int    `json:"input,omitempty"`
	Output    int    `json:"output,omitempty"`
	Cached    int    `json:"cached,omitempty"`
	ElapsedMS int64  `json:"elapsed_ms,omitempty"`
}

func (e Event) wire() wireEvent {
	at := ""
	if !e.At.IsZero() {
		at = e.At.UTC().Format(time.RFC3339Nano)
	}

	return wireEvent{
		At: at, Event: e.Code.String(), Session: e.Session, Turn: e.Turn, Request: e.Request, Item: e.Item,
		Mode: e.Mode.String(), Outcome: e.Outcome.String(), Reason: e.Reason.String(),
		Tool: e.Tool.String(), Point: e.Point.String(), Protocol: e.Protocol.String(),
		Tools: e.Tools, Count: e.Count, Attempt: e.Attempt, Status: e.Status,
		Input: e.Input, Output: e.Output, Cached: e.Cached, ElapsedMS: e.Elapsed.Milliseconds(),
	}
}

// MarshalJSON emits one stable JSON object without free-form text.
func (e Event) MarshalJSON() ([]byte, error) { return json.Marshal(e.wire()) }

// Line returns one JSONL record without the trailing newline. Empty means the
// event could not be encoded and must be dropped rather than emit partial JSON.
func Line(e Event) string {
	data, err := json.Marshal(e)
	if err != nil {
		return ""
	}

	return string(data)
}

// Format returns the same JSON record used in files and the TUI panel.
func Format(e Event) string { return Line(e) }

// Recorder keeps a bounded in-memory history for the TUI. It never writes
// to disk and drops the oldest record when full.
type Recorder struct {
	mu     sync.Mutex
	events []Event
	limit  int
}

func NewRecorder(limit int) *Recorder {
	if limit < 1 {
		limit = 200
	}

	return &Recorder{limit: limit}
}

func (r *Recorder) Add(e Event) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(r.events) == r.limit {
		copy(r.events, r.events[1:])
		r.events[len(r.events)-1] = e

		return
	}

	r.events = append(r.events, e)
}

func (r *Recorder) Events() []Event {
	if r == nil {
		return nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]Event(nil), r.events...)
}

// Lines returns JSONL records in order. A positive tail keeps only the newest n.
func (r *Recorder) Lines(tail int) []string {
	events := r.Events()
	if tail > 0 && len(events) > tail {
		events = events[len(events)-tail:]
	}

	if len(events) == 0 {
		return nil
	}

	lines := make([]string, 0, len(events))
	for _, e := range events {
		if line := Line(e); line != "" {
			lines = append(lines, line)
		}
	}

	return lines
}
