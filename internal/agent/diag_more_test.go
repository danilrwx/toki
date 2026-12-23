// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danilrwx/toki/internal/diag"
	"github.com/danilrwx/toki/internal/mcp"
)

type diagTools struct{ fail bool }

func (d diagTools) Definitions() []mcp.Definition {
	return []mcp.Definition{{Name: "lookup"}, {Name: "tool_search"}}
}

func (d diagTools) Close() {}

func (d diagTools) Prepare(name, _ string) (mcp.Prepared, error) {
	return mcp.Prepared{Name: name, Run: func(context.Context) (mcp.Result, error) {
		if d.fail {
			return mcp.Result{Text: "SECRET-MCP-ERROR", IsError: true}, nil
		}

		return mcp.Result{Text: "SECRET-MCP-OUTPUT"}, nil
	}}, nil
}

type canceledCommitStore struct{ fileStore }

func (canceledCommitStore) commit(*Session, *sessionMeta) error { return context.Canceled }

func recordsContain(records []map[string]any, event, key string, value any) bool {
	for _, r := range records {
		if r["event"] != event {
			continue
		}

		if key == "" || r[key] == value {
			return true
		}
	}

	return false
}

func recordsJSON(records []map[string]any) string {
	data, _ := json.Marshal(records)

	return string(data)
}

func TestDiagnosticRequestProtocolsAndModes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		model    Model
		mode     requestMode
		protocol string
		diagMode string
	}{
		{"chat text", Model{ID: "test"}, textOnly, "chat", "text"},
		{"chat tools", Model{ID: "test"}, withTools, "chat", "tools"},
		{"responses refresh", Model{ID: "test", Responses: true}, cacheRefresh, "responses", "refresh"},
		{"anthropic summary", Model{ID: "test", Anthropic: true}, summarizing, "anthropic", "summary"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			a := New(tc.model, nil, "")
			a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
				return completion{
					message: message{Role: "assistant", Content: "ok"}, promptTokens: 7, completionTokens: 3,
					measured: true, cached: new(2),
				}, nil
			})
			events := collectDiag(t, a)

			if _, err := a.complete(t.Context(), a.context(""), tc.mode, nil, nil); err != nil {
				t.Fatal(err)
			}

			records := events()
			if !recordsContain(records, "request.start", "protocol", tc.protocol) || !recordsContain(records, "request.start", "mode", tc.diagMode) {
				t.Fatalf("missing request start: %v", records)
			}

			if !recordsContain(records, "request.done", "mode", tc.diagMode) || !recordsContain(records, "request.done", "outcome", "ok") {
				t.Fatalf("missing request done: %v", records)
			}

			var done map[string]any

			for _, r := range records {
				if r["event"] == "request.done" {
					done = r
				}
			}

			if done["input"] != 7.0 || done["output"] != 3.0 || done["cached"] != 2.0 {
				t.Fatalf("usage counters missing: %v", done)
			}
		})
	}
}

func TestDiagnosticAsideRequest(t *testing.T) {
	t.Parallel()

	a := persistedAgent(t, t.TempDir())
	questions := a.StartSideQuestions()
	events := collectDiag(t, a)

	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		if r.mode != textOnly || len(r.tools) != 0 {
			t.Fatalf("wrong aside request mode: %+v", r.mode)
		}

		return completion{message: message{Role: "assistant", Content: "side answer"}, promptTokens: 9, completionTokens: 4, measured: true, cached: new(2)}, nil
	})

	if _, _, err := questions.Ask(t.Context(), "SECRET-QUESTION"); err != nil {
		t.Fatal(err)
	}

	records := events()
	if !recordsContain(records, "request.start", "mode", "aside") || !recordsContain(records, "request.done", "mode", "aside") || !recordsContain(records, "side.done", "outcome", "ok") {
		t.Fatalf("missing aside diagnostics: %v", records)
	}

	for _, r := range records {
		if _, ok := r["turn"]; ok {
			t.Fatalf("aside event attributed to a turn: %v", r)
		}

		if strings.Contains(recordsJSON([]map[string]any{r}), "SECRET-QUESTION") || strings.Contains(recordsJSON([]map[string]any{r}), "side answer") {
			t.Fatalf("aside leaked text: %v", r)
		}
	}
}

func TestDiagnosticToolKindsAndOutcomes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, callName, args, tool, outcome, reason string
		remote                                      diagTools
		bashExit                                    int
		cancel                                      bool
	}{
		{name: "bash failed", callName: "bash", args: `{"command":"false"}`, tool: "bash", outcome: "failed", reason: "tool_failed", bashExit: 2},
		{name: "mcp failed", callName: "lookup", args: `{}`, tool: "mcp", outcome: "failed", reason: "remote", remote: diagTools{fail: true}},
		{name: "search", callName: "tool_search", args: `{}`, tool: "search", outcome: "ok"},
		{name: "cancelled", callName: "bash", args: `{"command":"sleep"}`, tool: "bash", outcome: "cancelled", reason: "cancelled", cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			a := New(Model{ID: "test"}, nil, "")
			a.remote = tc.remote

			calls := 0
			a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
				calls++
				if calls == 1 {
					return completion{message: message{Role: "assistant", Calls: []call{invocationFor("a", tc.callName, tc.args)}}}, nil
				}

				if len(r.history) != 4 {
					t.Fatalf("wrong follow-up history length: %d", len(r.history))
				}

				return completion{message: message{Role: "assistant", Content: "done"}}, nil
			})

			ctx := t.Context()
			cancel := func() {}

			if tc.cancel {
				ctx, cancel = context.WithCancel(ctx)
				defer cancel()
			}

			a.shell = shellFunc(func(ctx context.Context, cmd string, _ []string) (shellOutput, error) {
				if cmd == "SECRET-COMMAND" {
					t.Fatal("command leaked into wrong place")
				}

				if tc.cancel {
					cancel()

					return shellOutput{}, ctx.Err()
				}

				return shellOutput{Text: "SECRET-BASH-OUTPUT", ExitCode: tc.bashExit}, nil
			})
			events := collectDiag(t, a)

			_, err := a.Turn(ctx, "task")

			if tc.cancel && !errors.Is(err, context.Canceled) {
				t.Fatal("expected cancellation", err)
			}

			if !tc.cancel && err != nil {
				t.Fatal(err)
			}

			records := events()
			if !recordsContain(records, "tool.start", "tool", tc.tool) {
				t.Fatalf("missing tool.start %s: %v", tc.tool, records)
			}

			found := false

			for _, r := range records {
				if r["event"] == "tool.done" && r["tool"] == tc.tool && r["outcome"] == tc.outcome && (tc.reason == "" || r["reason"] == tc.reason) {
					found = true

					if tc.cancel && r["elapsed_ms"] == nil {
						// Elapsed can be below one millisecond and is intentionally omitted when zero.
						continue
					}
				}
			}

			if !found {
				t.Fatalf("missing tool.done %s %s: %v", tc.tool, tc.outcome, records)
			}

			if tc.cancel && (!recordsContain(records, "turn.done", "outcome", "cancelled")) {
				t.Fatalf("missing cancelled turn: %v", records)
			}

			if tc.cancel && (recordsContain(records, "turn.done", "outcome", "ok") || recordsContain(records, "tool.done", "outcome", "ok")) {
				t.Fatalf("cancelled run reported success: %v", records)
			}

			if strings.Contains(recordsJSON(records), "SECRET-") {
				t.Fatalf("diagnostics leaked tool content: %s", recordsJSON(records))
			}
		})
	}
}

func TestDiagnosticRejectedBatchesAndRepair(t *testing.T) {
	t.Parallel()

	t.Run("large batch", func(t *testing.T) {
		t.Parallel()

		a := New(Model{ID: "test"}, nil, "")
		a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) { return shellOutput{Text: "ok"}, nil })

		calls := 0

		a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
			calls++
			if calls == 1 {
				batch := make([]call, 20)
				for i := range batch {
					batch[i] = invocationFor(fmt.Sprintf("id-%d", i), "bash", `{"command":"echo hi"}`)
				}

				return completion{message: message{Role: "assistant", Calls: batch}}, nil
			}

			return completion{message: message{Role: "assistant", Content: "done"}}, nil
		})

		if answer, err := a.Turn(t.Context(), "task"); err != nil || answer != "done" {
			t.Fatal(answer, err)
		}
	})

	t.Run("final request tools", func(t *testing.T) {
		t.Parallel()

		a := New(Model{ID: "test"}, nil, "")
		a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
			return completion{message: message{Role: "assistant", Calls: []call{invocationFor("a", "bash", `{"command":"echo hi"}`)}}}, nil
		})
		events := collectDiag(t, a)

		if _, err := a.turn(t.Context(), []Input{{Text: "task"}}, nil, 1, nil); err == nil {
			t.Fatal("expected final request rejection")
		}

		records := events()
		if !recordsContain(records, "tool.rejected", "reason", "final_tools") || !recordsContain(records, "request.done", "mode", "text") {
			t.Fatalf("missing final-tools evidence: %v", records)
		}
	})

	t.Run("repair", func(t *testing.T) {
		t.Parallel()

		a := New(Model{ID: "test"}, nil, "")
		calls := 0
		a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
			calls++
			if calls == 1 {
				return completion{message: message{Role: "assistant", Calls: []call{invocationFor("a", "bash", `{"command":"echo hi","extra":1}`)}}}, nil
			}

			return completion{message: message{Role: "assistant", Content: "done"}}, nil
		})
		events := collectDiag(t, a)

		if answer, err := a.Turn(t.Context(), "task"); err != nil || answer != "done" {
			t.Fatal(answer, err)
		}

		records := events()
		if !recordsContain(records, "tool.rejected", "reason", "arguments") || !recordsContain(records, "checkpoint.done", "point", "repair") {
			t.Fatalf("missing repair evidence: %v", records)
		}

		if recordsContain(records, "tool.start", "", "") || recordsContain(records, "tool.done", "", "") {
			t.Fatalf("repair executed a tool: %v", records)
		}
	})
}

func TestDiagnosticSteeringSkipsRemainingTools(t *testing.T) {
	t.Parallel()

	a := New(Model{ID: "test"}, nil, "")
	a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) {
		return shellOutput{Text: "ok"}, nil
	})
	calls := 0
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		calls++
		if calls == 1 {
			return completion{message: message{Role: "assistant", Calls: []call{
				invocationFor("a", "bash", `{"command":"one"}`), invocationFor("b", "bash", `{"command":"two"}`),
			}}}, nil
		}

		return completion{message: message{Role: "assistant", Content: "done"}}, nil
	})
	steers := 0
	take := func() []Input {
		steers++
		if steers == 3 {
			return []Input{{Text: "SECRET-STEERING"}}
		}

		return nil
	}
	events := collectDiag(t, a)

	if answer, err := a.turn(t.Context(), []Input{{Text: "task"}}, take, 20, nil); err != nil || answer != "done" {
		t.Fatal(answer, err)
	}

	records := events()
	if !recordsContain(records, "tool.skipped", "reason", "steering") || !recordsContain(records, "tool.skipped", "item", 2.0) {
		t.Fatalf("missing steering skip: %v", records)
	}

	started := 0

	for _, r := range records {
		if r["event"] == "tool.start" {
			started++

			if r["item"] != 1.0 {
				t.Fatalf("skipped tool started: %v", r)
			}
		}
	}

	if started != 1 || strings.Contains(recordsJSON(records), "SECRET-STEERING") {
		t.Fatalf("started=%d records=%s", started, recordsJSON(records))
	}
}

func TestDiagnosticJournalCommitFailure(t *testing.T) {
	t.Parallel()

	a := New(Model{ID: "test"}, nil, "")
	a.session.store = failingStore{}
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		return completion{message: message{Role: "assistant", Content: "SECRET-ANSWER"}}, nil
	})
	events := collectDiag(t, a)

	if _, err := a.Turn(t.Context(), "task"); err == nil {
		t.Fatal("expected save failure")
	}

	records := events()
	if !recordsContain(records, "journal.commit", "outcome", "failed") || !recordsContain(records, "turn.done", "outcome", "failed") {
		t.Fatalf("missing commit failure evidence: %v", records)
	}

	if recordsContain(records, "journal.commit", "outcome", "ok") {
		t.Fatalf("failed commit reported success: %v", records)
	}

	if strings.Contains(recordsJSON(records), "SECRET-ANSWER") {
		t.Fatalf("answer leaked: %s", recordsJSON(records))
	}
}

func TestDiagnosticCheckpointCancellation(t *testing.T) {
	t.Parallel()

	a := New(Model{ID: "test"}, nil, "")
	a.session.store = canceledCommitStore{}
	a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) {
		return shellOutput{Text: "ok"}, nil
	})
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		return completion{message: message{Role: "assistant", Calls: []call{invocationFor("a", "bash", `{"command":"x"}`)}}}, nil
	})
	events := collectDiag(t, a)

	_, err := a.Turn(t.Context(), "task")
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	records := events()
	if !recordsContain(records, "checkpoint.failed", "outcome", "cancelled") || !recordsContain(records, "tool.skipped", "reason", "checkpoint") {
		t.Fatalf("missing cancelled checkpoint evidence: %v", records)
	}

	want := []string{"request.done", "tool.prepare.start", "tool.prepare.done", "checkpoint.start", "checkpoint.failed", "tool.skipped"}
	for _, record := range records {
		if len(want) > 0 && record["event"] == want[0] {
			want = want[1:]
		}
	}

	if len(want) > 0 {
		t.Fatalf("missing ordered diagnostic phases %v: %v", want, records)
	}

	if recordsContain(records, "tool.start", "", "") || recordsContain(records, "tool.done", "", "") {
		t.Fatalf("tool ran after cancelled checkpoint: %v", records)
	}
}

func TestDiagnosticObserverRemovalStopsEvents(t *testing.T) {
	t.Parallel()

	a := New(Model{ID: "test"}, nil, "")
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		return completion{message: message{Role: "assistant", Content: "ok"}}, nil
	})
	events := collectDiag(t, a)
	a.OnDiagnostic(nil)

	if _, err := a.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}

	if got := events(); len(got) != 0 {
		t.Fatalf("observer still received events after removal: %v", got)
	}
}

func TestDiagnosticRetryReasonsAndModes(t *testing.T) {
	t.Parallel()

	t.Run("transport", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			a := New(Model{ID: "test", URL: "http://127.0.0.1", NoAuth: true}, nil, "")
			events := collectDiag(t, a)
			calls := 0
			a.backend.(*httpModel).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				_ = r.Body.Close()

				if calls == 1 {
					return nil, io.ErrUnexpectedEOF
				}

				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`))}, nil
			})

			if answer, err := a.Turn(t.Context(), "test"); err != nil || answer != "ok" {
				t.Fatal(answer, err)
			}

			records := events()
			if !recordsContain(records, "request.retry", "reason", "transport") || !recordsContain(records, "request.retry", "attempt", 2.0) || !recordsContain(records, "request.retry", "mode", "tools") {
				t.Fatalf("missing transport retry evidence: %v", records)
			}

			if draws := recordsContain(records, "request.done", "outcome", "ok"); !draws {
				t.Fatalf("missing completed request after retry: %v", records)
			}
		})
	})

	t.Run("http", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			a := New(Model{ID: "test", URL: "http://127.0.0.1", NoAuth: true}, nil, "")
			events := collectDiag(t, a)
			calls := 0
			a.backend.(*httpModel).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++

				_ = r.Body.Close()
				if calls == 1 {
					return &http.Response{StatusCode: 503, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("busy"))}, nil
				}

				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`))}, nil
			})

			if answer, err := a.Turn(t.Context(), "test"); err != nil || answer != "ok" {
				t.Fatal(answer, err)
			}

			records := events()
			if !recordsContain(records, "request.retry", "reason", "http") || !recordsContain(records, "request.retry", "status", 503.0) || !recordsContain(records, "request.retry", "attempt", 2.0) {
				t.Fatalf("missing HTTP retry evidence: %v", records)
			}

			if !recordsContain(records, "request.retry", "mode", "tools") || !recordsContain(records, "request.done", "outcome", "ok") {
				t.Fatalf("missing HTTP retry completion: %v", records)
			}
		})
	})

	t.Run("stream", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			a := New(Model{ID: "test", URL: "http://127.0.0.1", NoAuth: true, Responses: true}, nil, "")
			events := collectDiag(t, a)
			calls := 0
			a.backend.(*httpModel).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				_ = r.Body.Close()

				body := `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":8,"output_tokens":2}}}` + "\n\n"
				if calls == 1 {
					body = `data: {"type":"response.created"}` + "\n\n"
				}

				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})

			if answer, err := a.Turn(t.Context(), "test"); err != nil || answer != "ok" {
				t.Fatal(answer, err)
			}

			records := events()
			if !recordsContain(records, "request.retry", "reason", "stream") || !recordsContain(records, "request.retry", "attempt", 2.0) || !recordsContain(records, "request.retry", "mode", "tools") {
				t.Fatalf("missing stream retry evidence: %v", records)
			}

			if !recordsContain(records, "request.done", "protocol", "responses") || !recordsContain(records, "request.done", "outcome", "ok") {
				t.Fatalf("missing stream completion: %v", records)
			}
		})
	})
}

func TestDiagnosticDevBuildOnly(t *testing.T) {
	t.Parallel()

	if diag.Available {
		if diag.OpenFileLog(t.TempDir()) == nil {
			t.Fatal("dev build did not open diagnostic log")
		}

		return
	}

	if diag.OpenFileLog(t.TempDir()) != nil {
		t.Fatal("release build opened diagnostic log")
	}
}

func TestDiagnosticFailureClassificationTable(t *testing.T) {
	t.Parallel()

	transport := &url.Error{Op: "Get", URL: "https://SECRET-URL", Err: errors.New("SECRET-ERROR")}

	cases := []struct {
		name    string
		err     error
		outcome diag.Outcome
		reason  diag.Reason
	}{
		{"ok", nil, diag.OK, diag.NoReason},
		{"cancel", context.Canceled, diag.Cancelled, diag.CancelReason},
		{"timeout", context.DeadlineExceeded, diag.Failed, diag.TimeoutReason},
		{"context full", RequestIssue{Kind: ContextFull, Detail: "SECRET"}, diag.Failed, diag.ContextFullReason},
		{"context suspected", RequestIssue{Kind: ContextSuspected, Detail: "SECRET"}, diag.Failed, diag.ContextSuspectedReason},
		{"extended disabled", RequestIssue{Kind: ExtendedDisabled, Detail: "SECRET"}, diag.Failed, diag.ExtendedDisabledReason},
		{"rate limited", RequestIssue{Kind: RateLimited, Detail: "SECRET"}, diag.Failed, diag.RateLimitedReason},
		{"login", RequestIssue{Kind: LoginRequired, Detail: "SECRET"}, diag.Failed, diag.LoginRequiredReason},
		{"retention", RequestIssue{Kind: RetentionRejected, Detail: "SECRET"}, diag.Failed, diag.RetentionRejectedReason},
		{"keepalive", RequestIssue{Kind: KeepaliveRejected, Detail: "SECRET"}, diag.Failed, diag.KeepaliveRejectedReason},
		{"summary", RequestIssue{Kind: SummaryTooLarge, Detail: "SECRET"}, diag.Failed, diag.SummaryTooLargeReason},
		{"model", RequestIssue{Kind: ModelChanged, Detail: "SECRET"}, diag.Failed, diag.ModelChangedReason},
		{"transport", transport, diag.Failed, diag.TransportReason},
		{"arguments", errArguments, diag.Failed, diag.ArgumentsReason},
		{"remote", errRemote, diag.Failed, diag.RemoteReason},
		{"internal", errors.New("SECRET-INTERNAL"), diag.Failed, diag.InternalReason},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			outcome, reason := diagFailure(tc.err)
			if outcome != tc.outcome || reason != tc.reason {
				t.Fatalf("got %v/%v, want %v/%v", outcome, reason, tc.outcome, tc.reason)
			}
		})
	}
}

func TestDiagnosticExtendedContextDenial(t *testing.T) {
	t.Parallel()

	a := New(Model{ID: "test"}, nil, "")
	a.SetContextPolicy(ContextPolicy{StandardLimit: 10, Budget: DisabledBudget})
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		t.Fatal("transport called despite disabled extended context")
		return completion{}, nil
	})
	events := collectDiag(t, a)

	if _, err := a.Turn(t.Context(), strings.Repeat("SECRET-PROMPT", 20)); err == nil {
		t.Fatal("expected extended context denial")
	}

	records := events()
	if !recordsContain(records, "turn.done", "reason", "extended_disabled") || !recordsContain(records, "turn.done", "outcome", "failed") {
		t.Fatalf("missing extended context evidence: %v", records)
	}

	if recordsContain(records, "request.start", "", "") || strings.Contains(recordsJSON(records), "SECRET-PROMPT") {
		t.Fatalf("unexpected request event or leaked prompt: %s", recordsJSON(records))
	}
}

func TestDiagnosticSummaryIgnoresWorkingContextLimit(t *testing.T) {
	t.Parallel()

	a := New(Model{ID: "test"}, nil, "")
	a.session.ContextTokens = 1000
	a.SetContextPolicy(ContextPolicy{StandardLimit: 100, Budget: DisabledBudget})
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		return completion{message: message{Role: "assistant", Content: "brief"}, promptTokens: 4, completionTokens: 2, measured: true}, nil
	})
	events := collectDiag(t, a)

	reply, err := a.complete(t.Context(), []message{{Role: "user", Content: "tiny"}}, summarizing, nil, nil)
	if err != nil || reply.Content != "brief" {
		t.Fatal(reply.Content, err)
	}

	records := events()
	if !recordsContain(records, "request.start", "mode", "summary") || !recordsContain(records, "request.done", "mode", "summary") {
		t.Fatalf("missing summary request evidence: %v", records)
	}

	// The same working context blocks a normal request before the transport.
	if _, err := a.complete(t.Context(), []message{{Role: "user", Content: strings.Repeat("x ", 200)}}, textOnly, nil, nil); err == nil {
		t.Fatal("normal request bypassed the working-context limit")
	}
}

func TestDiagnosticAsideSnapshotTracksStreamingRequest(t *testing.T) {
	t.Parallel()

	a := persistedAgent(t, t.TempDir())
	q := a.StartSideQuestions()
	events := collectDiag(t, a)

	snapshots := 0
	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		if r.preview != nil {
			if len(r.history) == 2 {
				t.Fatal("streaming preview was copied into the aside snapshot")
			}

			snapshots++
		}

		return completion{message: message{Role: "assistant", Content: "ok"}, measured: true, promptTokens: 3, completionTokens: 2}, nil
	})

	if _, err := a.complete(t.Context(), append(a.context(""), message{Role: "user", Content: "new"}), textOnly, nil, func(string) {}); err != nil {
		t.Fatal(err)
	}

	if snapshots != 1 {
		t.Fatalf("preview callback count = %d", snapshots)
	}

	if _, _, err := q.Ask(t.Context(), "side"); err != nil {
		t.Fatal(err)
	}

	records := events()
	if !recordsContain(records, "request.start", "mode", "aside") || !recordsContain(records, "side.done", "outcome", "ok") {
		t.Fatalf("missing aside evidence: %v", records)
	}

	if !recordsContain(records, "request.done", "input", 3.0) {
		t.Fatalf("aside usage missing: %v", records)
	}
}

func TestDiagnosticMergesReportedLimitsAndCommitsAsideUsage(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	s, err := OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(s.Close)

	a, err := s.Start(Model{ID: "test"}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		return completion{
			message: message{Role: "assistant", Content: "answer"}, promptTokens: 12, completionTokens: 5,
			measured: true, cached: new(4),
			limits: Limits{FiveHour: Quota{Remaining: 77, Seen: time.Unix(100, 0)}},
		}, nil
	})
	events := collectDiag(t, a)

	if _, err := a.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}

	q := a.StartSideQuestions()

	if a.Limits().FiveHour.Remaining != 77 {
		t.Fatalf("limits not merged: %+v", a.Limits())
	}

	if _, _, err := q.Ask(t.Context(), "question"); err != nil {
		t.Fatal(err)
	}

	if err := a.FinishSideQuestions(); err != nil {
		t.Fatal(err)
	}

	if a.Usage().Requests != 1 || a.Session().Total.Requests != 2 {
		t.Fatalf("aside usage not committed: turn=%+v total=%+v", a.Usage(), a.Session().Total)
	}

	reloaded, err := s.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()

	if reloaded.Total.Requests != 2 {
		t.Fatalf("aside usage not persisted: %+v", reloaded.Total)
	}

	records := events()
	if !recordsContain(records, "request.done", "cached", 4.0) || !recordsContain(records, "request.done", "mode", "aside") {
		t.Fatalf("missing usage diagnostics: %v", records)
	}
}
