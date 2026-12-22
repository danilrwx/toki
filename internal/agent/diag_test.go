// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/danilrwx/toki/internal/diag"
)

func collectDiag(t *testing.T, a *Agent) func() []map[string]any {
	t.Helper()

	var mu sync.Mutex

	var records []map[string]any

	a.OnDiagnostic(func(e diag.Event) {
		data, err := json.Marshal(e)
		if err != nil {
			t.Error(err)
			return
		}

		var obj map[string]any
		if err := json.Unmarshal(data, &obj); err != nil {
			t.Error(err)
			return
		}

		mu.Lock()

		records = append(records, obj)
		mu.Unlock()
	})

	return func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()

		return append([]map[string]any(nil), records...)
	}
}

func diagNames(records []map[string]any) []string {
	names := make([]string, len(records))
	for i, r := range records {
		names[i], _ = r["event"].(string)
	}

	return names
}

func hasDiag(records []map[string]any, event, key, value string) bool {
	for _, r := range records {
		if r["event"] == event && key != "" && r[key] == value {
			return true
		}
	}

	return false
}

func TestDiagnosticToolLifecycle(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	s, err := OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(s.Close)

	a, err := s.Start(Model{ID: "fixture"}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	a.remote = &stubTools{}
	a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) {
		return shellOutput{Text: "ok"}, nil
	})
	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		result := completion{message: message{Role: "assistant"}, promptTokens: 10, completionTokens: 2, measured: true}
		if len(r.history) == 2 {
			result.Calls = []call{invocationFor("a", "bash", `{"command":"secret-command"}`), invocationFor("b", "lookup", `{"q":"secret-argument"}`)}
		} else {
			result.Content = "SECRET-ANSWER"
		}

		return result, nil
	})
	events := collectDiag(t, a)

	if _, err := a.Turn(t.Context(), "SECRET-PROMPT"); err != nil {
		t.Fatal(err)
	}

	records := events()
	for _, want := range []struct{ event, key, value string }{
		{"turn.start", "mode", "main"},
		{"request.start", "protocol", "chat"},
		{"request.done", "outcome", "ok"},
		{"tool.start", "tool", "bash"},
		{"tool.done", "tool", "bash"},
		{"tool.done", "tool", "mcp"},
		{"checkpoint.done", "point", "before_tool"},
		{"checkpoint.done", "point", "after_tool"},
		{"journal.commit", "outcome", "ok"},
		{"turn.done", "outcome", "ok"},
	} {
		if !hasDiag(records, want.event, want.key, want.value) {
			t.Fatalf("missing %s %s=%s in %v", want.event, want.key, want.value, diagNames(records))
		}
	}

	for _, r := range records {
		if r["session"] != a.Session().ID() {
			t.Fatalf("missing session correlation: %v", r)
		}

		encoded, _ := json.Marshal(r)
		for _, secret := range []string{"SECRET-PROMPT", "SECRET-ANSWER", "secret-command", "secret-argument"} {
			if strings.Contains(string(encoded), secret) {
				t.Fatalf("diagnostic leaked %q: %s", secret, encoded)
			}
		}
	}
}

func TestDiagnosticCheckpointFailureSkipsTool(t *testing.T) {
	t.Parallel()

	a := New(Model{ID: "fixture"}, nil, "")
	a.session.store = failingStore{}
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		return completion{message: message{Role: "assistant", Calls: []call{invocationFor("a", "bash", `{"command":"false"}`)}}}, nil
	})
	events := collectDiag(t, a)

	if _, err := a.Turn(t.Context(), "SECRET"); err == nil {
		t.Fatal("expected failure")
	}

	records := events()
	if !hasDiag(records, "checkpoint.failed", "outcome", "failed") || !hasDiag(records, "tool.skipped", "reason", "checkpoint") {
		t.Fatalf("missing failure evidence: %v", records)
	}

	for _, r := range records {
		if r["event"] == "tool.start" || r["event"] == "tool.done" {
			t.Fatalf("tool event emitted despite failed checkpoint: %v", r)
		}
	}
}

func TestDiagnosticCancellation(t *testing.T) {
	t.Parallel()

	a := persistedAgent(t, t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	a.backend = modelFunc(func(ctx context.Context, _ modelRequest) (completion, error) {
		cancel()
		<-ctx.Done()

		return completion{}, ctx.Err()
	})
	events := collectDiag(t, a)

	if _, err := a.Turn(ctx, "cancel"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	records := events()
	if !hasDiag(records, "request.done", "outcome", "cancelled") || !hasDiag(records, "turn.done", "outcome", "cancelled") {
		t.Fatalf("missing cancellation evidence: %v", diagNames(records))
	}

	if hasDiag(records, "request.done", "outcome", "ok") || hasDiag(records, "tool.start", "", "") {
		t.Fatalf("cancelled operation reported success: %v", diagNames(records))
	}
}

func TestDiagnosticDisabledByDefault(t *testing.T) {
	t.Parallel()

	if diag.Available {
		t.Skip("development build enables explicit observers")
	}

	a := New(Model{ID: "fixture"}, nil, "")
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		return completion{message: message{Role: "assistant", Content: "ok"}}, nil
	})

	if _, err := a.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}
}

func TestDiagnosticRequestFailureReasonWithoutServerText(t *testing.T) {
	t.Parallel()

	a := New(Model{ID: "fixture"}, nil, "")
	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		return completion{}, RequestIssue{Kind: RateLimited, Detail: "SERVER-SECRET-TEXT"}
	})
	events := collectDiag(t, a)

	if _, err := a.Turn(t.Context(), "PROMPT-SECRET"); err == nil {
		t.Fatal("expected failure")
	}

	records := events()
	if !hasDiag(records, "request.done", "reason", "rate_limited") || !hasDiag(records, "turn.done", "reason", "rate_limited") {
		t.Fatalf("missing rate limit evidence: %v", records)
	}

	for _, r := range records {
		data, _ := json.Marshal(r)
		if strings.Contains(string(data), "SERVER-SECRET-TEXT") || strings.Contains(string(data), "PROMPT-SECRET") {
			t.Fatalf("leaked text: %s", data)
		}
	}

	if hasDiag(records, "tool.start", "", "") || hasDiag(records, "journal.commit", "", "") {
		t.Fatalf("failed request produced success evidence: %v", records)
	}
}
