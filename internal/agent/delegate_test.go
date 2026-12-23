// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func delegatedCall(id, raw string) call {
	c := call{ID: id, Type: "function"}
	c.Function.Name = "agent"
	c.Function.Arguments = raw

	return c
}

func delegationFixture(t *testing.T, handler http.HandlerFunc) (*Agent, Model, string) {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	home := t.TempDir()

	s, err := OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(s.Close)

	m := Model{URL: srv.URL, ID: "local", NoAuth: true, ContextWindow: 64000}

	a, err := s.Start(m, "local", nil, "\nmandatory rule")
	if err != nil {
		t.Fatal(err)
	}

	a.SetInteractive()
	a.SetDelegation(DefaultDelegation())

	return a, m, home
}

func childReply(w http.ResponseWriter, answer string) {
	_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":80}}}`, answer)
}

func oneBatch(calls ...call) modelFunc {
	return func(_ context.Context, r modelRequest) (completion, error) {
		m := message{Role: "assistant", Content: "ok"}
		if r.history[len(r.history)-1].Role != "tool" {
			m = message{Role: "assistant", Calls: calls}
		}

		return completion{message: m}, nil
	}
}

func TestChildParallelAndRecovery(t *testing.T) {
	second := make(chan struct{})
	a, m, home := delegationFixture(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)

		body := string(raw)
		if strings.Contains(body, `"name":"agent"`) || strings.Contains(body, `"name":"background"`) || !strings.Contains(body, "mandatory rule") || strings.Contains(body, "parent-only") {
			t.Error("incorrect child context or capabilities")
		}

		if strings.Contains(body, "first task") {
			select {
			case <-second:
			case <-time.After(3 * time.Second):
				t.Error("serialized")
			}

			childReply(w, "first")

			return
		}

		close(second)
		childReply(w, "second")
	})

	a.backend = oneBatch(delegatedCall("one", `{"task":"first task"}`), delegatedCall("two", `{"task":"second task"}`))
	if _, err := a.Turn(t.Context(), "parent-only"); err != nil {
		t.Fatal(err)
	}

	msgs := a.session.Messages
	if len(msgs) != 6 || msgs[3].CallID != "one" || msgs[3].Content != "first" || msgs[4].CallID != "two" || msgs[4].Content != "second" {
		t.Fatal("wrong ordered results", len(msgs))
	}

	id := a.session.ID()
	a.session.Close()

	for range 2 {
		s, err := OpenSessionAt(home, home, true)
		if err != nil {
			t.Fatal(err)
		}

		if s.ID() != id {
			t.Fatal("latest stolen")
		}

		b, err := s.Start(m, "local", nil, "")
		if err != nil {
			t.Fatal(err)
		}

		b.SetDelegation(DefaultDelegation())

		list := b.Children().List()
		if len(list) != 2 || list[0].Usage.Input != 100 || list[1].Usage.Cached != 80 || len(b.Children().Transcript(1)) != 2 || len(b.ChildEvents()) != 0 {
			t.Fatal(list)
		}

		s.Close()
	}
}

func TestDelegationValidation(t *testing.T) {
	a, m, _ := delegationFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected child") })
	d := DefaultDelegation()
	d.Background = false
	d.PerTurn = 1
	m.URL = "https://elsewhere.invalid"
	d.Heavy = Route{Model: "other", Target: m}
	a.SetDelegation(d)

	for _, raw := range []string{`{"task":""}`, `{"task":"x","background":false}`, `{"task":"x","complexity":"heavy"}`, `{"task":"x","fork":null}`, `{"task":"x","action":"list"}`, `{"task":"x","complexity":"other"}`} {
		if _, err := a.prepareChild(raw, 0); err == nil {
			t.Fatal(raw)
		}
	}

	for _, p := range []provider{{}, {Responses: true}, {Anthropic: true}} {
		req := modelRequest{mode: withTools, tools: a.definitions(a.remote)}

		raw, _ := json.Marshal(req.body(p))
		if !strings.Contains(string(raw), `"name":"agent"`) || strings.Contains(string(raw), "background") {
			t.Fatal(string(raw))
		}
	}

	good := delegatedCall("a", `{"task":"ok"}`)
	if _, err := a.commands([]call{good, delegatedCall("b", `{"task":"two"}`)}, a.remote, 0, 0); err == nil {
		t.Fatal("per-turn limit")
	}

	d.Enabled = false
	a.SetDelegation(d)

	if len(a.definitions(a.remote)) != 0 {
		t.Fatal("tool still exposed")
	}

	if _, err := a.commands([]call{good}, a.remote, 0, 0); err == nil {
		t.Fatal("disabled tool executed")
	}
}

func TestChildBackgroundDelivery(t *testing.T) {
	release := make(chan struct{})
	a, m, home := delegationFixture(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
			childReply(w, "background result")
		case <-r.Context().Done():
		}
	})
	a.backend = oneBatch(delegatedCall("a", `{"task":"later","background":true}`))

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	_, err := a.Turn(ctx, "start")

	close(release)

	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-a.Children().Wake():
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	a.session.Close()

	for i := range 2 {
		s, err := OpenSessionAt(home, home, true)
		if err != nil {
			t.Fatal(err)
		}

		b, err := s.Start(m, "local", nil, "")
		if err != nil {
			t.Fatal(err)
		}

		b.SetDelegation(DefaultDelegation())

		events := b.ChildEvents()
		if len(events) != 1-i {
			t.Fatal(events)
		}

		if i == 0 {
			if events[0].Result != "background result" {
				t.Fatal(events)
			}

			b.backend = modelFunc(func(context.Context, modelRequest) (completion, error) { return completion{}, context.Canceled })
			_, _ = b.StreamTurn(ctx, Input{TaskEvent: true, Text: events[0].Result, ChildEvents: []int{1}}, nil, nil)
		}

		s.Close()
	}
}

func TestChildContextAndRoutes(t *testing.T) {
	a, m, _ := delegationFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	a.session.Messages = append(a.session.Messages, message{Role: "user", Content: "prior prompt"}, message{Role: "assistant", Content: "prior answer"})
	a.session.Digest = &recapDigest{After: 3, Text: "current recap"}
	a.session.Messages = append(a.session.Messages, message{Role: "user", Content: "parent-only"})
	d := DefaultDelegation()
	d.Light = Route{Model: "other", Target: m, Reasoning: "low", Policy: a.contextPolicy}
	d.Heavy = Route{Model: "other", Target: m, Reasoning: "high", Policy: a.contextPolicy}
	a.SetDelegation(d)

	c, err := a.prepareChild(`{"task":"test","complexity":"light"}`, 3)
	if err != nil || c.model.Reasoning != "low" || !strings.Contains(c.instructions, "current recap") || len(c.history) > 0 {
		t.Fatal(c, err)
	}

	c, err = a.prepareChild(`{"task":"test","complexity":"heavy","fork":true}`, 3)
	if err != nil || c.model.Reasoning != "high" || len(c.history) != 4 || c.history[3].Content != "parent-only" {
		t.Fatal(c, err)
	}

	d.ForkTokens = 2
	d.Context = "fresh"
	a.SetDelegation(d)

	if _, err := a.prepareChild(`{"task":"test","fork":true}`, 3); err == nil {
		t.Fatal("oversized fork")
	}

	c, err = a.prepareChild(`{"task":"test"}`, 3)
	if err != nil || strings.Contains(c.instructions, "current recap") || len(c.history) > 0 {
		t.Fatal(c, err)
	}

	d.Context = "compact"
	a.SetDelegation(d)

	c, err = a.prepareChild(`{"task":"test"}`, 4)
	if err != nil || strings.Contains(c.instructions, "current recap") {
		t.Fatal("stale recap")
	}

	d.MaxCost = .1
	a.SetDelegation(d)

	if _, err := a.prepareChild(`{"task":"test"}`, 3); err == nil {
		t.Fatal("unknown prices accepted")
	}
}

func TestChildCancellationAndDetach(t *testing.T) {
	for _, mode := range []string{"cancel", "detach", "timeout", "close"} {
		t.Run(mode, func(t *testing.T) {
			ready := make(chan struct{})
			release := make(chan struct{})
			a, _, _ := delegationFixture(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)

				close(ready)

				select {
				case <-r.Context().Done():
				case <-release:
					childReply(w, "detached answer")
				}
			})

			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()

			d := DefaultDelegation()
			if mode == "timeout" {
				d.Timeout = 250 * time.Millisecond
			}

			a.SetDelegation(d)
			a.backend = oneBatch(delegatedCall("a", `{"task":"wait"}`))

			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()

			done := make(chan error, 1)

			go func() { _, err := a.Turn(ctx, "go"); done <- err }()

			select {
			case <-ready:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}

			switch mode {
			case "cancel":
				cancel()
			case "detach":
				if a.DetachChild() != 1 {
					t.Fatal("cannot detach")
				}
			case "close":
				a.session.Close()
			}

			select {
			case err := <-done:
				if (err != nil) != (mode == "cancel" || mode == "close") {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("turn blocked")
			}

			if mode == "detach" {
				cancel()

				if !a.Children().Stop(1) {
					t.Fatal("background task was cancelled with turn")
				}
			}

			if mode != "close" {
				a.session.Close()
			}

			resumed, err := OpenSessionAt(a.session.paths.home, a.session.paths.cwd, true)
			if err != nil {
				t.Fatal(err)
			}

			b, err := resumed.Start(a.config(), a.session.Alias, nil, "")
			if err != nil {
				t.Fatal(err)
			}

			b.SetDelegation(DefaultDelegation())

			list := b.Children().List()
			if len(list) != 1 || list[0].Ended.IsZero() || !list[0].Failed || list[0].Background != (mode == "detach") {
				t.Fatal(list)
			}

			resumed.Close()
		})
	}
}

func TestChildBatchValidationAndBarriers(t *testing.T) {
	a, _, home := delegationFixture(t, func(w http.ResponseWriter, r *http.Request) {
		childReply(w, "checked")
	})
	shell := delegatedCall("bash1", `{"command":"echo before > sequence"}`)
	shell.Function.Name = "bash"

	a.backend = oneBatch(shell, delegatedCall("bad", `{"task":"x","fork":1}`))
	if _, err := a.Turn(t.Context(), "rejected"); err == nil {
		t.Fatal("batch accepted")
	}

	if _, err := os.Stat(filepath.Join(home, "sequence")); !os.IsNotExist(err) {
		t.Fatal("ran partial batch")
	}

	after := shell
	after.ID = "bash2"
	after.Function.Arguments = `{"command":"echo after >> sequence"}`

	a.backend = oneBatch(shell, delegatedCall("a", `{"task":"check"}`), after)
	if _, err := a.Turn(t.Context(), "mixed"); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(home, "sequence"))
	if err != nil || string(data) != "before\nafter\n" {
		t.Fatal(err, string(data))
	}
}

func TestAgentForkProjectionAndAccounting(t *testing.T) {
	a, _, _ := delegationFixture(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		text := string(body)
		if strings.Contains(text, "archived raw") || strings.Contains(text, "delegation-id") || !strings.Contains(text, "summary only") || !strings.Contains(text, "fork job") {
			t.Error("fork contains wrong history")
		}

		childReply(w, "full delegated answer")
	})
	a.session.Messages = append(a.session.Messages, message{Role: "user", Content: "archived raw"}, message{Role: "assistant", Content: "prior answer"})
	a.session.Summary = &contextSummary{FirstKept: 3, Text: "summary only"}
	d := DefaultDelegation()
	d.ResultTokens = 2
	a.SetDelegation(d)
	a.model.Prices = &Prices{Input: 1, Output: 2, Cached: new(0.25)}

	a.backend = oneBatch(delegatedCall("delegation-id", `{"task":"fork job","fork":true}`))
	if _, err := a.Turn(t.Context(), "fork current"); err != nil {
		t.Fatal(err)
	}

	list := a.Children().List()

	u := list[0].Usage
	if !u.CostKnown || u.Cost != 54e-6 || u.Cached != 80 || !strings.Contains(list[0].Result, "truncated") || a.session.Total.Input != 0 {
		t.Fatal(list, a.session.Total)
	}

	entries := a.Children().Transcript(1)
	if entries[len(entries)-1].Text != "full delegated answer" {
		t.Fatal(entries)
	}

	log, err := a.session.ActivityLog(false)
	if err != nil {
		t.Fatal(err)
	}

	stats := log.Summary(time.Now(), 0, false)
	if stats.Total.Input != 100 || stats.Total.Output != 7 || stats.Total.Cached != 80 || stats.Sessions != 1 {
		t.Fatal(stats)
	}
}

func TestChildMixedBatch(t *testing.T) {
	release := make(chan struct{})
	a, _, _ := delegationFixture(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "slow task") {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}

		childReply(w, "done")
	})
	a.backend = oneBatch(delegatedCall("async", `{"task":"slow task","background":true}`), delegatedCall("sync", `{"task":"fast task"}`))

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	_, err := a.Turn(ctx, "mix")

	close(release)

	msgs := a.session.Messages
	if err != nil || len(msgs) != 6 || !strings.Contains(msgs[3].Content, "a1") || msgs[4].Content != "done" {
		t.Fatal(err, len(msgs))
	}

	select {
	case <-a.Children().Wake():
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	if len(a.ChildEvents()) != 1 {
		t.Fatal("missing pending event")
	}

	a.session.Binding = "different"
	if len(a.ChildEvents()) != 0 {
		t.Fatal("cross-connection event")
	}
}

func TestAgentCheckpointFailure(t *testing.T) {
	a, _, _ := delegationFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("launched without saved intent") })
	a.session.store = failingStore{}

	a.backend = oneBatch(delegatedCall("one", `{"task":"check"}`))
	if _, err := a.Turn(t.Context(), "go"); err == nil || len(a.Children().List()) > 0 {
		t.Fatal(err)
	}
}

func TestAgentUnknownUsageAndCostGuard(t *testing.T) {
	for _, known := range []bool{false, true} {
		a := New(Model{ID: "test"}, nil, "")
		a.costLimit = 0.01
		a.requestLimit = 4
		a.session.Total = Usage{Requests: 1, CostKnown: known, Cost: 0.01}

		a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
			t.Fatal("over budget")
			return completion{}, nil
		})
		if _, err := a.Turn(t.Context(), "test"); err == nil {
			t.Fatal("cost guard did not stop")
		}
	}
}

func TestDisabledDelegationAndEventLimit(t *testing.T) {
	a, _, _ := delegationFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("child started") })
	d := DefaultDelegation()
	d.Enabled = false
	a.SetDelegation(d)

	raw := delegatedCall("x", `{"task":"x"}`)
	if _, err := a.commands([]call{raw}, a.remote, 0, 0); err == nil {
		t.Fatal("disabled tool accepted")
	}

	if len(a.definitions(a.remote)) != 0 {
		t.Fatal("disabled tool advertised")
	}

	d.Enabled = true
	a.SetDelegation(d)

	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		for _, tool := range r.tools {
			if tool.Name == "agent" {
				return completion{message: message{Role: "assistant", Calls: []call{raw}}}, nil
			}
		}

		return completion{message: message{Role: "assistant", Content: "done"}}, nil
	})
	if _, err := a.StreamTurn(t.Context(), Input{TaskEvent: true, Text: "result"}, nil, nil); err != nil {
		t.Fatal(err)
	}

	if len(a.Children().List()) != 0 {
		t.Fatal("notification spawned agent")
	}
}

func TestCloseCancelsRunningAndQueuedBackgroundChildren(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	a, _, home := delegationFixture(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)

		started <- struct{}{}

		select {
		case <-r.Context().Done():
		case <-release:
			childReply(w, "finished")
		}
	})

	defer close(release)

	d := DefaultDelegation()
	d.Parallel = 1
	a.SetDelegation(d)

	a.backend = oneBatch(delegatedCall("one", `{"task":"one","background":true}`), delegatedCall("two", `{"task":"two","background":true}`))
	if _, err := a.Turn(t.Context(), "start"); err != nil {
		t.Fatal(err)
	}

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("child did not start")
	}

	pool := a.Children()
	for _, info := range pool.List() {
		if !info.Ended.IsZero() {
			t.Fatal("live child marked done")
		}
	}

	if len(a.ChildEvents()) != 0 {
		t.Fatal("early event")
	}

	if _, err := a.StreamTurn(t.Context(), Input{TaskEvent: true, ChildEvents: []int{1}}, nil, nil); err == nil {
		t.Fatal("accepted premature event")
	}

	done := make(chan struct{})

	go func() { a.session.Close(); close(done) }()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("session close blocked on background child")
	}

	if len(started) > 0 {
		t.Fatal("queued request ran during shutdown")
	}

	for _, info := range pool.List() {
		if !info.Stopped || info.Ended.IsZero() {
			t.Fatal(info)
		}
	}

	s, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if s.ID() != a.session.ID() {
		t.Fatal("changed latest")
	}
}
