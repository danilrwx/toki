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
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danilrwx/toki/internal/agent/output"
	"github.com/danilrwx/toki/internal/mcp"
)

type modelFunc func(context.Context, modelRequest) (completion, error)

func (f modelFunc) Complete(ctx context.Context, r modelRequest) (completion, error) {
	return f(ctx, r)
}

type shellFunc func(context.Context, string, []string) (shellOutput, error)

func (f shellFunc) Run(ctx context.Context, cmd string, env []string) (shellOutput, error) {
	return f(ctx, cmd, env)
}

type stubTools struct{ closed, called bool }

func (s *stubTools) Definitions() []mcp.Definition { return []mcp.Definition{{Name: "lookup"}} }
func (s *stubTools) Close()                        { s.closed = true }
func (s *stubTools) Prepare(name, args string) (mcp.Prepared, error) {
	if name != "lookup" {
		return mcp.Prepared{}, errors.New("unknown tool")
	}

	return mcp.Prepared{Name: name, Run: func(context.Context) (mcp.Result, error) { s.called = true; return mcp.Result{Text: name + args}, nil }}, nil
}

func invocationFor(id, name, args string) call {
	c := call{ID: id, Type: "function"}
	c.Function.Name = name
	c.Function.Arguments = args

	return c
}

func TestLoopWithoutProcesses(t *testing.T) {
	t.Parallel()

	a := New(Model{ID: "fixture"}, nil, "")
	tools := &stubTools{}
	a.remote = tools
	a.shell = shellFunc(func(_ context.Context, cmd string, _ []string) (shellOutput, error) {
		if cmd != "test" {
			t.Fatal(cmd)
		}

		return shellOutput{Text: "failed", ExitCode: 2}, nil
	})

	var completed []ToolFinished

	a.OnToolFinished(func(done ToolFinished) { completed = append(completed, done) })

	var events []ToolEvent

	a.emit = func(e ToolEvent) { events = append(events, e) }
	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		if r.mode != withTools || len(r.tools) != 1 || r.tools[0].Name != "lookup" {
			t.Fatal("wrong request")
		}

		result := completion{message: message{Role: "assistant"}, promptTokens: 100, completionTokens: 5, measured: true}

		switch len(r.history) {
		case 2:
			result.Calls = []call{invocationFor("a", "bash", `{"command":"test"}`), invocationFor("b", "lookup", `{}`)}
		case 5:
			if r.history[3].Content != "exit 2\nfailed" || r.history[3].BashOK || r.history[4].Content != "lookup{}" {
				t.Fatal("unexpected tool output")
			}

			result.Content = "done"
		default:
			t.Fatal("unexpected request")
		}

		return result, nil
	})

	answer, err := a.Turn(t.Context(), "task")
	if err != nil || answer != "done" || !tools.closed || !tools.called || len(events) != 2 || events[0].Command != "test" || events[1].Name != "lookup" || a.Usage().Input != 200 {
		t.Fatal(err, answer, events)
	}

	if len(completed) != 2 || completed[0].Success || !completed[1].Success {
		t.Fatal(completed)
	}

	if got := a.Session().ToolRecords(); len(got) != 2 || got[1].Finished.Success || got[1].Command != "test" || got[0].Output != "lookup{}" {
		t.Fatal(got)
	}

	if stats := a.ContextStats(); stats.MeasuredResults != 2 || stats.OriginalBytes != len("exit 2\nfailedlookup{}") || stats.ProjectedBytes != stats.OriginalBytes {
		t.Fatal(stats)
	}
}

func TestRejectedResponseAccounting(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, wire string
		stream     bool
	}{
		{"length", `{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"partial"}}],"usage":{"prompt_tokens":4000,"completion_tokens":200}}`, false},
		{"empty", `{"choices":[],"usage":{"prompt_tokens":4000,"completion_tokens":200}}`, false},
		{"incomplete", `data: {"type":"response.incomplete","response":{"status":"incomplete","usage":{"input_tokens":4000,"output_tokens":200}}}`, true},
		{"failed", `data: {"type":"response.failed","response":{"status":"failed","usage":{"input_tokens":4000,"output_tokens":200}}}`, true},
		{"invalid batch", `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","name":"bash","arguments":"{}"},{"type":"unexpected"}],"usage":{"input_tokens":4000,"output_tokens":200}}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New(Model{}, nil, "")
			a.emit = func(ToolEvent) { t.Fatal("rejected call executed") }

			a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
				if tc.stream {
					return new(Limits).streamResponses(strings.NewReader(tc.wire), true, nil)
				}

				return parseChat([]byte(tc.wire), true)
			})
			if _, err := a.Turn(t.Context(), "test"); err == nil {
				t.Fatal("accepted bad reply")
			}

			u := a.Usage()
			if !u.Complete || u.Input != 4000 || u.Output != 200 || u.Requests != 1 || a.session.Total != u {
				t.Fatal(u)
			}
		})
	}
}

func persistedAgent(t *testing.T, home string) *Agent {
	t.Helper()

	s, err := OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(s.Close)

	a, err := s.Start(Model{ID: "test", ChatGPT: true, Responses: true, URL: "https://api.openai.com/v1/responses"}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		return completion{message: message{Role: "assistant", Content: "answer"}, promptTokens: 8000, completionTokens: 12, measured: true, cached: new(7800)}, nil
	})
	if _, err = a.Turn(t.Context(), "test"); err != nil {
		t.Fatal(err)
	}

	return a
}

func TestRefreshDoesNotSelectSession(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	a := persistedAgent(t, home)
	b := persistedAgent(t, home)

	now := a.session.Cache.At.Add(4 * time.Minute)

	a.now = func() time.Time { return now }
	if _, err := a.RefreshCache(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := a.SetEffort("high"); err != nil {
		t.Fatal(err)
	}

	b.session.Close()

	resumed, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()

	if resumed.ID() != b.session.ID() {
		t.Fatal("inactive session took latest")
	}

	a.session.Close()

	previous, err := resumed.OpenSaved(a.session.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer previous.Close()

	if previous.Effort == nil || *previous.Effort != "high" || previous.Refreshes.Requests != 1 {
		t.Fatal("missing committed metadata")
	}
}

type failingStore struct{ fileStore }

func (failingStore) commit(*Session, *sessionMeta) error { return errors.New("commit failed") }
func TestMetadataCommitBoundary(t *testing.T) {
	t.Parallel()
	a := persistedAgent(t, t.TempDir())
	s := a.session
	s.store = failingStore{}
	m := a.config()

	m.ID = "new"
	if a.SwitchModel("new", m) == nil || a.SetEffort("high") == nil || s.Alias != "test" || s.Effort != nil || a.model.ID != "test" {
		t.Fatal("failed commit escaped")
	}

	s.store = nil
	// A broken selection pointer cannot turn a committed settings change into an error.
	latest := filepath.Join(s.root, "latest")
	if err := os.Remove(latest); err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(latest, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := a.SwitchModel("new", m); err != nil {
		t.Fatal(err)
	}

	disk := Session{dir: s.dir}
	if err := disk.load(); err != nil || disk.Alias != s.Alias || s.Alias != "new" {
		t.Fatal(err, disk.Alias, s.Alias)
	}
}

func TestRecoveryBetweenTools(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	a := persistedAgent(t, home)
	s := a.session

	batch := message{Role: "assistant"}
	for i := range 3 {
		batch.Calls = append(batch.Calls, invocationFor(fmt.Sprint(i), "bash", `{"command":"test"}`))
	}

	s.Messages = append(s.Messages, batch, message{Role: "tool", CallID: "0", Content: "exit 0\nok"})
	if err := s.checkpoint("1", nil); err != nil {
		t.Fatal(err)
	}

	s.Close()

	recovered, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()

	tail := recovered.Messages[len(recovered.Messages)-3:]
	if tail[0].CallID != "1" || !strings.Contains(tail[0].Content, "unknown") || tail[1].CallID != "2" || !strings.Contains(tail[1].Content, "Skipped") || tail[2].Role != "assistant" {
		t.Fatal("wrong interrupted batch")
	}
}

func FuzzToolAndResponseBoundaries(f *testing.F) {
	f.Add(`{"command":"echo ok"}`)
	f.Add(strings.Repeat("identical line\n", 80))
	f.Add(`data: {"type":"response.completed","response":{"status":"incomplete"}}`)
	f.Add(`{"choices":[{"finish_reason":"length"}]}`)
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 65536 {
			return
		}

		if cmd, err := parseBash(raw); err == nil && (strings.TrimSpace(cmd) == "" || strings.ContainsRune(cmd, 0)) {
			t.Fatal("invalid command accepted")
		}

		chat, e1 := parseChat([]byte(raw), true)

		stream, e2 := new(Limits).streamResponses(strings.NewReader(raw), true, nil)
		if e1 != nil && len(chat.Calls) > 0 || e2 != nil && len(stream.Calls) > 0 {
			t.Fatal("rejected response exposed executable calls")
		}

		for _, cmd := range []string{"cat log", "go test ./...", "kubectl get pods"} {
			if preview := output.Preview(cmd, raw); len(preview) > len(raw) {
				t.Fatal("preview grew")
			}
		}

		if output.Preview("cat log # raw", raw) != raw {
			t.Fatal("raw output modified")
		}
	})
}

func TestCheckpointFailureSkipsCommand(t *testing.T) {
	t.Parallel()

	a := New(Model{}, func(ToolEvent) { t.Fatal("tool started without checkpoint") }, "")
	a.session.store = failingStore{}

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		return completion{message: message{Role: "assistant", Calls: []call{invocationFor("a", "bash", `{"command":"false"}`)}}}, nil
	})
	if _, err := a.Turn(t.Context(), "task"); err == nil {
		t.Fatal("missing error")
	}

	m := a.session.Messages
	if len(m) != 5 || !strings.Contains(m[3].Content, "Skipped:") {
		t.Fatal("command reported as executed")
	}
}

func TestJournalRetryAfterUncommittedTail(t *testing.T) {
	t.Parallel()
	a := persistedAgent(t, t.TempDir())
	s := a.session
	// Simulate process loss between journal sync and metadata rename.
	s.Messages = append(s.Messages, message{Role: "user", Content: "uncommitted"})
	if _, err := s.appendJournal(); err != nil {
		t.Fatal(err)
	}

	snapshot := Session{dir: s.dir}
	if err := snapshot.load(); err != nil || len(snapshot.Messages) != 3 {
		t.Fatal("uncommitted tail visible", err)
	}

	s.Messages[3].Content = "replacement"

	s.Messages = append(s.Messages, message{Role: "assistant", Content: "done"})
	if err := s.save(); err != nil {
		t.Fatal(err)
	}

	snapshot = Session{dir: s.dir}
	if err := snapshot.load(); err != nil || len(snapshot.Messages) != 5 || snapshot.Messages[3].Content != "replacement" {
		t.Fatal("retry failed", err)
	}
}

func TestProjectPathsAreExplicit(t *testing.T) {
	t.Parallel()
	home, dir := t.TempDir(), t.TempDir()

	s, err := OpenSessionAt(home, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	a, err := s.Start(Model{ID: "fixture"}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "marker"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(home, "own-home"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := a.bash(t.Context(), `test -f marker && test -f "$HOME/own-home"`)
	if err != nil || !out.success() {
		t.Fatal("wrong workspace", err)
	}
}

type fixtureToken struct{}

func (fixtureToken) Token(context.Context) (string, error) { return "fixture", nil }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// Both protocols must bill the same work, including a rejected request. No
// real HTTP server, credential files, environment overrides or Bash here.
func TestProtocolContract(t *testing.T) {
	for _, responses := range []bool{false, true} {
		t.Run(map[bool]string{true: "responses", false: "chat"}[responses], func(t *testing.T) {
			t.Parallel()

			model := Model{ID: "fixture", URL: "https://fixture.invalid", Responses: responses}
			a := New(model, nil, "")
			wire := newHTTPModel(model.provider(), "")
			a.backend = wire
			wire.auth = fixtureToken{}
			calls := 0
			wire.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++

				if req.Header.Get("Authorization") != "Bearer fixture" {
					t.Fatal("wrong token source")
				}

				raw, err := io.ReadAll(req.Body)
				if err != nil {
					t.Fatal(err)
				}

				if !strings.Contains(string(raw), "data:image/png;base64,QQ==") {
					t.Fatal("image not forwarded")
				}

				code := http.StatusOK
				usage := `"usage":{"prompt_tokens":200,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":150}}`
				payload := `"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"finished"}}]`

				if responses {
					usage = `"usage":{"input_tokens":200,"output_tokens":10,"input_tokens_details":{"cached_tokens":150}}`
					payload = `"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"finished"}]}]`
				}

				data := "{" + payload + "," + usage + "}"
				if responses {
					data = `data: {"type":"response.completed","response":` + data + "}\n\n"
				}

				if calls == 2 {
					code = http.StatusBadRequest
					data = `{"error":{"message":"not for display"},` + usage + "}"
				}

				return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(data))}, nil
			})

			if text, err := a.StreamTurn(t.Context(), Input{Text: "question", Images: []string{"data:image/png;base64,QQ=="}}, nil, nil); err != nil || text != "finished" {
				t.Fatal(err, text)
			}

			if _, err := a.Turn(t.Context(), "follow-up"); err == nil || strings.Contains(err.Error(), "not for display") {
				t.Fatal("missing or unsafe error")
			}

			stats := a.Stats()
			if stats.Total.Input != 400 || stats.Total.Output != 20 || stats.Total.Cached != 300 || stats.Total.Requests != 2 || stats.Turn.Input != 200 {
				t.Fatal(stats)
			}
		})
	}
}

func TestInterruptedTransportAndRestart(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	a := persistedAgent(t, home)
	a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
		if r.history[len(r.history)-1].Role == "tool" {
			return completion{}, context.DeadlineExceeded
		}

		return completion{message: message{Role: "assistant", Calls: []call{invocationFor("unique", "bash", `{"command":"count"}`)}}, promptTokens: 1200, completionTokens: 20, measured: true}, nil
	})
	calls := 0

	a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) {
		calls++
		return shellOutput{Text: "executed"}, nil
	})
	if _, err := a.Turn(t.Context(), "task"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	if _, err := OpenSessionAt(home, home, true); err == nil {
		t.Fatal("opened locked session")
	}

	a.session.Close()

	s, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if calls != 1 || s.Total.Input != 9200 || s.Messages[len(s.Messages)-2].Content != "exit 0\nexecuted" || s.Running {
		t.Fatal("result or usage lost after transport timeout")
	}
}

func TestLastTurnSurvivesResume(t *testing.T) {
	t.Parallel()
	home := t.TempDir()

	a := persistedAgent(t, home)
	if _, err := a.Turn(t.Context(), "next"); err != nil {
		t.Fatal(err)
	}

	before := a.Stats()
	a.session.Close()

	s, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	b, err := s.Start(a.config(), "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	if stats := b.Stats(); stats.Turn != before.Turn || stats.Total != before.Total || stats.Turn.Requests != 1 || stats.Total.Requests != 2 {
		t.Fatal(stats)
	}
}

func TestFailureHistory(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	a := persistedAgent(t, home)
	count := 0
	a.backend = modelFunc(func(_ context.Context, req modelRequest) (completion, error) {
		count++
		switch count {
		case 1:
			return completion{message: message{Role: "assistant", Calls: []call{invocationFor("once", "bash", `{"command":"test"}`)}}}, nil
		case 2:
			return new(Limits).streamResponses(strings.NewReader(`data: {"type":"error","code":"rate_limit_exceeded","message":"private-fixture"}`), true, nil)
		case 3:
			return completion{}, errors.New("private-fixture")
		default:
			return completion{message: message{Role: "assistant", Content: "recovered"}}, nil
		}
	})

	a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) { return shellOutput{Text: "ok"}, nil })
	for _, q := range []string{"test", "retry", "continue"} {
		if _, err := a.Turn(t.Context(), q); (err == nil) != (q == "continue") {
			t.Fatal(q, err)
		}
	}

	a.session.Close()

	s, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var entries []Entry
	for entry := range s.Transcript {
		entries = append(entries, entry)
	}

	tail := entries[len(entries)-4:]
	if tail[0].Kind != FailureEntry || !tail[0].RanTool || !strings.Contains(tail[0].Text, "rate_limit_exceeded") || tail[1].Kind != FailureEntry || tail[1].RanTool || tail[3].Text != "recovered" {
		t.Fatal(tail)
	}

	wire, err := json.Marshal(s.projection())
	if err != nil || bytes.Contains(wire, []byte("rate_limit_exceeded")) {
		t.Fatal("sent diagnostic to model")
	}

	for _, name := range []string{"session.json", "messages.jsonl"} {
		data, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil || bytes.Contains(data, []byte("private-fixture")) {
			t.Fatal("raw error saved", name)
		}
	}
}

func TestFirstFailureCanResume(t *testing.T) {
	home := t.TempDir()

	s, err := OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}

	a, err := s.Start(Model{ID: "test"}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) { return completion{}, context.DeadlineExceeded })
	if _, err := a.Turn(t.Context(), "task"); err == nil {
		t.Fatal("missing error")
	}

	s.Close()

	resumed, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()

	if !resumed.HasTranscript() || resumed.HasTurns() || len(resumed.Failures) != 1 || resumed.Failures[0].Text != "Request timed out" {
		t.Fatal("lost error or replayed rejected prompt")
	}
}

func TestReplyStatsSurviveResumeAndStayLocal(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	a := persistedAgent(t, home)

	a.model.Prices = &Prices{Input: 2, Output: 10, Cached: new(0.1), Reference: true}
	if _, err := a.Turn(t.Context(), "priced"); err != nil {
		t.Fatal(err)
	}

	before, ok := a.session.LastReplyStats()
	if !ok || !before.Turn.CostKnown || !before.Turn.ReferenceCost {
		t.Fatal(before)
	}

	a.session.Close()

	resumed, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()

	if at := resumed.PromptTime(resumed.MessageCount() - 2); at.IsZero() || !at.Equal(a.session.PromptTime(a.session.MessageCount()-2)) {
		t.Fatal("lost prompt timestamp")
	}

	if got, ok := resumed.LastReplyStats(); !ok || got != before {
		t.Fatal("reply statistics changed", got)
	}

	found := 0

	for entry := range resumed.Transcript {
		if entry.Kind == AnswerEntry && entry.Reply != nil {
			found++
		}
	}

	if found != 2 {
		t.Fatal("reply statistics lost")
	}

	for _, body := range []map[string]any{a.model.chatBody(resumed.projection()), a.model.responsesBody(resumed.projection())} {
		raw, err := json.Marshal(body)
		if err != nil || bytes.Contains(raw, []byte("local_reply_stats")) || bytes.Contains(raw, []byte("local_at")) {
			t.Fatal("stats crossed wire", err)
		}
	}
}

func TestCrossProtocolSwitchRoundTrip(t *testing.T) {
	home := t.TempDir()

	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		n := calls.Add(1)

		if r.URL.Path == "/chat/completions" {
			if bytes.Contains(raw, []byte("reasoning-fixture")) || !bytes.Contains(raw, []byte(`"tool_call_id":"call_toki_2_0"`)) {
				t.Error("incorrect Chat Completions projection")
			}

			if bytes.Contains(raw, []byte(`"tool_call_id":"call_b"`)) {
				_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"second answer"}}]}`)
			} else {
				_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"call_b","type":"function","function":{"name":"bash","arguments":"{\"command\":\"second\"}"}}]}}]}`)
			}

			return
		}

		var output string

		switch n {
		case 1:
			output = `[{"type":"reasoning","encrypted_content":"reasoning-fixture"},{"type":"function_call","call_id":"call_a","name":"bash","arguments":"{\"command\":\"first\"}"}]`
		case 2:
			output = `[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"first answer"}]}]`
		default:
			if !bytes.Contains(raw, []byte("reasoning-fixture")) || !bytes.Contains(raw, []byte(`"call_id":"call_toki_6_0","name":"bash","type":"function_call"`)) {
				t.Error("return lost replay or portable call")
			}

			output = `[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"restored"}]}]`
		}

		_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":%s}}\n\n", output)
	}))
	defer srv.Close()

	first := Model{ID: "a", Provider: "first", URL: srv.URL + "/responses", Responses: true, NoAuth: true}
	second := Model{ID: "b", Provider: "second", URL: srv.URL + "/chat/completions", NoAuth: true}

	s, err := OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}

	a, err := s.Start(first, "a", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	executed := 0

	a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) {
		executed++
		return shellOutput{Text: "result"}, nil
	})
	if _, err := a.Turn(t.Context(), "question"); err != nil {
		t.Fatal(err)
	}

	if err := a.SwitchModel("b", second); err == nil {
		t.Fatal("switched without approval")
	}

	if err := a.ApproveConnection("b", second); err != nil {
		t.Fatal(err)
	}

	if _, err := a.Turn(t.Context(), "followup"); err != nil {
		t.Fatal(err)
	}

	if err := a.SwitchModel("a", first); err != nil {
		t.Fatal("old connection asked again", err)
	}

	if _, err := a.Turn(t.Context(), "back"); err != nil || executed != 2 || calls.Load() != 5 {
		t.Fatal(err, executed, calls.Load())
	}

	s.Close()

	resumed, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()

	if _, err := resumed.Start(first, "a", nil, ""); err != nil {
		t.Fatal(err)
	}
}

func TestFirstFailureDisplacesOlderChat(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	old := persistedAgent(t, home)
	old.session.Close()

	s, err := OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}

	a, err := s.Start(Model{ID: "fixture"}, "fixture", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) { return completion{}, context.DeadlineExceeded })
	if _, err := a.Turn(t.Context(), "test"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	id := s.ID()
	s.Close()

	resumed, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()

	if resumed.ID() != id || resumed.HasTurns() || len(resumed.Failures) != 1 {
		t.Fatal("wrong chat or missing failure")
	}
}

func TestLocalEventOrderAfterResume(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	a := persistedAgent(t, home)
	model := a.config()

	model.ID = "second"
	if err := a.SwitchModel("second", model); err != nil {
		t.Fatal(err)
	}

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) { return completion{}, context.DeadlineExceeded })
	if _, err := a.Turn(t.Context(), "test"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	a.session.Close()

	resumed, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()

	var order []EntryKind

	for entry := range resumed.Transcript {
		if entry.Kind == ModelEntry || entry.Kind == FailureEntry {
			order = append(order, entry.Kind)
		}
	}

	if len(order) != 2 || order[0] != ModelEntry || order[1] != FailureEntry {
		t.Fatal(order)
	}
}

func TestReferenceChecksConnectionBinding(t *testing.T) {
	t.Parallel()
	home := t.TempDir()

	source, other := persistedAgent(t, home), persistedAgent(t, home)
	if _, err := other.session.Reference(source.session.ID()); err != nil {
		t.Fatal(err)
	}

	other.session.Binding = "different"
	if _, err := other.session.Reference(source.session.ID()); err == nil {
		t.Fatal("accepted foreign binding")
	}
}

func TestPruneRechecksSelection(t *testing.T) {
	t.Parallel()
	a := persistedAgent(t, t.TempDir())
	s := a.session
	s.Close()

	age := time.Now().Add(-time.Hour)
	old := age.Add(-time.Hour)

	marker := filepath.Join(s.dir, "selected")
	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}

	list, err := s.List()
	if err != nil || len(list) != 1 || !list[0].Updated.Before(age) {
		t.Fatal(list, err)
	}

	opened, err := s.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}

	err = opened.SelectOpened()
	opened.Close()

	if err != nil {
		t.Fatal(err)
	}

	if removed, err := s.PruneSaved(s.ID(), age); err != nil || removed || !s.Saved() {
		t.Fatal("pruned a recently selected session", err)
	}

	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}

	if removed, err := s.PruneSaved(s.ID(), age); err != nil || !removed || s.Saved() {
		t.Fatal("did not prune old session", err)
	}
}

func TestActivityRequiresLockAndDurableTurn(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	a, b := persistedAgent(t, home), persistedAgent(t, home)
	check := func(want *Session) {
		t.Helper()

		if id, err := latestID(want.root); err != nil || id != want.ID() {
			t.Fatalf("latest %s, want %s: %v", id, want.ID(), err)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		cancel()
		return completion{}, context.Canceled
	})
	if _, err := a.Turn(ctx, "cancel"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	check(b.session)

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) { return completion{}, context.DeadlineExceeded })
	if _, err := a.Turn(t.Context(), "timeout"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	check(b.session)

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		if err := b.IncludeLocal("later", "done"); err != nil {
			t.Fatal(err)
		}

		return completion{message: message{Role: "assistant", Content: "slow answer"}}, nil
	})
	if _, err := a.Turn(t.Context(), "slow"); err != nil {
		t.Fatal(err)
	}

	check(b.session)

	if err := os.Remove(filepath.Join(b.session.root, "latest")); err != nil {
		t.Fatal(err)
	}

	check(b.session)

	a.backend = b.backend
	if _, err := a.Turn(t.Context(), "active"); err != nil {
		t.Fatal(err)
	}

	check(a.session)
	b.session.Close()

	if err := b.session.SelectOpened(); err == nil {
		t.Fatal("activated closed session")
	}

	check(a.session)
}

type failedSelection struct{ fileStore }

func (failedSelection) activate(*Session, activity) error { return errors.New("selection failed") }

func TestSelectionFailureKeepsCommittedAnswer(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	a.session.store = failedSelection{}

	var events []ToolEvent

	a.emit = func(e ToolEvent) { events = append(events, e) }

	answer, err := a.Turn(t.Context(), "next")
	if err != nil || answer != "answer" || len(events) != 1 || events[0].SelectionError == nil {
		t.Fatal(answer, err, events)
	}
}

func TestFailedLocalCommitPreservesTranscript(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	s := a.session
	before := len(s.Messages)
	tokens := s.ContextTokens

	s.store = failingStore{}
	if err := a.IncludeLocal("fixture", "not committed"); err == nil || len(s.Messages) != before || s.ContextTokens != tokens {
		t.Fatal(err, len(s.Messages), s.ContextTokens)
	}
}

func TestSelectionFailureDoesNotReplayTool(t *testing.T) {
	home := t.TempDir()
	a := persistedAgent(t, home)
	s := a.session
	s.store = failedSelection{}
	runs, warnings, requests := 0, 0, 0
	a.emit = func(e ToolEvent) {
		if e.SelectionError != nil {
			warnings++
		}
	}
	a.shell = shellFunc(func(context.Context, string, []string) (shellOutput, error) {
		runs++
		return shellOutput{Text: "observed"}, nil
	})

	a.backend = modelFunc(func(context.Context, modelRequest) (completion, error) {
		requests++
		if requests == 1 {
			return completion{message: message{Role: "assistant", Calls: []call{invocationFor("once", "bash", `{"command":"fixture"}`)}}}, nil
		}

		return completion{message: message{Role: "assistant", Content: "finished"}}, nil
	})
	if answer, err := a.Turn(t.Context(), "task"); err != nil || answer != "finished" || warnings != 1 || runs != 1 {
		t.Fatal(answer, err, warnings, runs)
	}

	s.Close()

	disk, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()

	tail := disk.Messages[len(disk.Messages)-2:]
	if tail[0].CallID != "once" || tail[1].Content != "finished" || disk.Running || len(disk.Failures) != 0 {
		t.Fatal("wrong journal after reopen")
	}
}
