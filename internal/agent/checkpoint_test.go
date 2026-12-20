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
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkpointChat(t *testing.T) *Agent {
	t.Helper()
	dir := t.TempDir()
	a := persistedAgent(t, dir)
	s := a.session
	s.Messages = append(s.Messages, message{Role: "user", Content: "keep this text", Images: []string{"data:image/png;base64,QQ=="}})
	large := strings.Repeat("a", 4096)

	for i, cmd := range []string{"cat settings", "cat other # raw", "false", "cat stable", "mcp"} {
		id := string(rune('a' + i))
		c := invocationFor(id, "bash", `{"command":"`+cmd+`"}`)

		m := message{Role: "tool", CallID: id, Content: "exit 0\n" + large, Command: cmd, BashOK: true}
		switch cmd {
		case "false":
			m.Content = "exit 1\n" + large
			m.BashOK = false
		case "cat settings":
			m.Content = "exit 0\n" + large[:512]
		case "mcp":
			c = invocationFor(id, "lookup", `{}`)
			m.Command = ""
			m.BashOK = false
			m.MCPOK = true
			m.Content = large
		}

		s.Messages = append(s.Messages, message{Role: "assistant", Calls: []call{c}}, m)
	}

	for _, file := range []string{"settings", "stable"} {
		value := large
		if file == "settings" {
			value = strings.Repeat("b", 512)
		}

		if err := os.WriteFile(filepath.Join(dir, file), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	s.Messages = append(s.Messages, message{Role: "assistant", Content: "old answer"}, message{Role: "user", Content: "recent", Images: []string{"data:image/png;base64,Qg=="}}, message{Role: "assistant", Content: "recent answer"}, message{Role: "user", Content: "newest"}, message{Role: "assistant", Content: "done"})
	if err := s.save(); err != nil {
		t.Fatal(err)
	}

	return a
}

func TestCheckpointRoundTrip(t *testing.T) {
	t.Parallel()
	a := checkpointChat(t)
	s := a.session
	original, _ := json.Marshal(s.Messages)
	journal := filepath.Join(s.dir, "messages.jsonl")
	before, _ := os.ReadFile(journal)

	if saved, err := a.Compact(true); err != nil || saved < 2000 {
		t.Fatal(saved, err)
	}

	history := a.context("")
	if len(history) != len(s.Messages) || len(history[3].Images) != 0 || !strings.Contains(history[3].Content, "keep this text") || len(history[len(history)-4].Images) != 1 {
		t.Fatal("wrong image policy")
	}

	for i, m := range history {
		if m.CallID != s.Messages[i].CallID || m.Role != s.Messages[i].Role {
			t.Fatal("broken tool pairing")
		}
	}

	if !strings.Contains(history[5].Content, "Outdated") || history[7].Content != s.Messages[7].Content || history[9].Content != s.Messages[9].Content {
		t.Fatal("wrong results archived")
	}

	stats := a.ContextStats()
	if stats.ArchivedImages != 1 || stats.Stale != 1 || stats.ArchivedTools != 3 || stats.Repeats != 0 {
		t.Fatal(stats)
	}

	if saved, err := a.Compact(true); err != nil || saved != 0 {
		t.Fatal("not idempotent", err)
	}

	fork, child, err := a.Branch(true, "")
	if err != nil {
		t.Fatal(err)
	}
	defer fork.Close()

	if child.ContextStats().ArchivedTools != 3 {
		t.Fatal("fork lost projection")
	}

	if err := child.RestoreContext(); err != nil || a.ContextStats().ArchivedTools != 3 {
		t.Fatal("shared checkpoint", err)
	}

	path := filepath.Join(a.outputDir, checkpointEntry{Index: 5}.name(s.Messages[5].Content))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	s.Close()

	restored, err := fork.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()

	b, err := restored.Start(a.config(), "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	if data, err := os.ReadFile(path); err != nil || string(data) != s.Messages[5].Content {
		t.Fatal("archive not recovered", err)
	}

	if got := b.context(""); got[5].Content != history[5].Content {
		t.Fatal("unstable projection")
	}

	if err := b.RestoreContext(); err != nil {
		t.Fatal(err)
	}

	after, _ := os.ReadFile(journal)

	restoredJSON, _ := json.Marshal(b.context(""))
	if !bytes.Equal(before, after) || !bytes.Equal(original, restoredJSON) || !restored.ContextPaused {
		t.Fatal("destructive checkpoint")
	}
}

func TestBudgetProtectsWarmPrefix(t *testing.T) {
	t.Parallel()

	a := checkpointChat(t)
	for _, budget := range []int{0, 11000, 9500} {
		a.SetContextPolicy(ContextPolicy{Budget: budget})

		if saved, err := a.Compact(false); err != nil || saved != 0 {
			t.Fatal(budget, saved, err)
		}
	}

	a.session.Cache.Read = 0
	if saved, err := a.Compact(false); err != nil || saved == 0 {
		t.Fatal("cold cache at 80%", saved, err)
	}

	if err := a.RestoreContext(); err != nil {
		t.Fatal(err)
	}

	a.SetContextPolicy(ContextPolicy{Budget: 7000})

	if saved, err := a.Compact(false); err != nil || saved != 0 {
		t.Fatal("restore did not pause auto", err)
	}

	if err := a.ResumeCompaction(); err != nil {
		t.Fatal(err)
	}

	a.session.Cache.Read = 7800
	calls := 0

	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		calls++

		if !strings.Contains(r.history[5].Content, "$TOKI_OUTPUT/") {
			t.Error("checkpoint not applied before request")
		}

		return completion{message: message{Role: "assistant", Content: "done"}}, nil
	})
	if _, err := a.Turn(t.Context(), "continue"); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
}

func TestCheckpointFailureKeepsHistory(t *testing.T) {
	t.Parallel()
	a := checkpointChat(t)

	a.session.store = failingStore{}
	if _, err := a.Compact(true); err == nil || len(a.session.Archived) != 0 {
		t.Fatal("published failed checkpoint")
	}

	a.session.store = nil
	if err := os.Rename(a.outputDir, a.outputDir+"-missing"); err != nil {
		t.Fatal(err)
	}

	if _, err := a.Compact(true); err == nil || len(a.session.Archived) != 0 {
		t.Fatal("published missing log")
	}
}

func TestCheckpointEditedBranch(t *testing.T) {
	t.Parallel()

	a := checkpointChat(t)
	if _, err := a.Compact(true); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ index, results int }{{3, 0}, {15, 3}} {
		s, child, err := a.EditBranch(tc.index)
		if err != nil {
			t.Fatal(err)
		}

		if child.ContextStats().ArchivedTools != tc.results || s.Saved() {
			t.Fatal("wrong checkpoint for branch", tc.index)
		}

		s.Close()
	}
}

func TestCompactionCost(t *testing.T) {
	a := New(Model{Prices: &Prices{Input: 2, Cached: new(1.5)}}, nil, "")
	if a.worthCompacting(5000) {
		t.Fatal("missing counters")
	}

	a.session.Cache = CacheSample{Input: 5000, Read: 4000}
	if a.worthCompacting(1000) || !a.worthCompacting(1001) {
		t.Fatal("expected rate-adjusted break-even point")
	}
}
