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
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCacheDrops(t *testing.T) {
	a := &Agent{session: &Session{}}
	observe := func(input, read int) {
		m := completion{promptTokens: input}
		if read >= 0 {
			m.cached = &read
		}

		a.record(m)
	}
	observe(4000, 0)
	observe(4000, 3600)
	observe(4000, 2000)
	observe(4000, 600)
	observe(4000, 0)
	observe(4000, 0)
	observe(4000, 3800)
	observe(3999, 0)
	observe(4000, 3800)
	observe(4000, -1)
	observe(4000, 0)

	if events := a.CacheAlerts(); len(events) != 2 || events[0].After.Read != 600 || events[1].After.Read != 0 || a.usage.Misses != 1 || a.usage.Drops != 1 || a.session.Total != a.usage || len(a.CacheAlerts()) != 0 {
		t.Fatal(events, a.usage)
	}

	a.resetUsage()
	observe(5000, 4900)
	observe(5000, 0)

	if a.usage.Misses != 1 || a.usage.Drops != 0 || a.session.Total.Misses != 2 || a.session.Total.Drops != 1 {
		t.Fatal(a.usage, a.session.Total)
	}
}

func TestAlertKeepsMissPrefix(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	history := a.context("")
	prefix := func(mode requestMode) (prefixState, PrefixReport) {
		body := modelRequest{model: a.model, history: history, mode: mode}.body(a.provider)

		wire, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}

		return trace(a.prefix, body, history, wire)
	}
	a.prefix, a.report = prefix(withTools)
	next, report := prefix(textOnly)
	a.record(completion{promptTokens: 10000, measured: true, cached: new(0), report: report, prefix: next})
	next, report = prefix(textOnly)
	a.record(completion{promptTokens: 10100, measured: true, cached: new(10000), report: report, prefix: next})

	alerts := a.CacheAlerts()
	if len(alerts) != 1 || alerts[0].Prefix.Tools || !a.Stats().Prefix.Tools {
		t.Fatal(alerts)
	}

	if err := a.session.save(); err != nil {
		t.Fatal(err)
	}

	disk := Session{dir: a.session.dir}
	if err := disk.load(); err != nil {
		t.Fatal(err)
	}

	event := disk.LastAlert
	if event == nil || event.Request != 2 || event.After.Read != 0 || len(event.Prefix.Removed) != 1 || event.Prefix.Removed[0] != "bash" {
		t.Fatal(event)
	}
}

func TestWireHistoryUsesEncodedArray(t *testing.T) {
	for _, field := range []string{"messages", "input"} {
		const array = `[{"content":"test ] [ \"input\""}]`

		prefix := `{"extra":{"messages":[]},"` + field + `":`
		data := []byte(prefix + array + `,"stream":true}`)

		got := wireHistory(data)
		if string(got) != array[:len(array)-1] || &got[0] != &data[len(prefix)] {
			t.Fatal("wrong wire prefix or extra copy", field)
		}
	}
}

func TestCachePrefixAcrossSideRequests(t *testing.T) {
	for _, kind := range []string{"btw", "handoff", "summary"} {
		t.Run(kind, func(t *testing.T) {
			a := persistedAgent(t, t.TempDir())
			read := 7800
			a.backend = modelFunc(func(_ context.Context, r modelRequest) (completion, error) {
				body := r.body(a.provider)

				wire, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}

				prefix, report := trace(r.prefix, body, r.history, wire)

				return completion{message: message{Role: "assistant", Content: "answer"}, prefix: prefix, report: report, measured: true, promptTokens: 8000, completionTokens: 12, cached: new(read)}, nil
			})
			turn := func(q string) {
				if _, err := a.Turn(t.Context(), q); err != nil {
					t.Fatal(err)
				}
			}
			turn(strings.Repeat("older decision ", 1000))
			turn("recent")

			before := a.session.Total.Requests
			read = 100

			var err error

			switch kind {
			case "btw":
				_, _, err = a.SideQuestion(t.Context(), "aside")
			case "handoff":
				_, _, err = a.Handoff(t.Context(), "continue")
			case "summary":
				_, err = a.Summarize(t.Context(), "")
			}

			if err != nil {
				t.Fatal(err)
			}

			if !a.Stats().Prefix.Tools || a.session.Total.Requests != before+1 || a.session.Cache.Read != 7800 {
				t.Fatal("side request changed cache baseline or lost usage")
			}

			read = 0

			turn("next")

			alerts := a.CacheAlerts()
			if len(alerts) != 1 {
				t.Fatal(alerts)
			}

			p := alerts[0].Prefix
			if alerts[0].Before.Read != 7800 || !p.Tools || len(p.Added) != 0 || p.AppendOnly == (kind == "summary") || p.Compacted != (kind == "summary") {
				t.Fatal(alerts)
			}
		})
	}
}
