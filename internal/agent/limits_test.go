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
	"net/http"
	"strings"
	"testing"
)

func TestSubscriptionLimits(t *testing.T) {
	var a Limits

	h := http.Header{}
	h.Set("x-codex-primary-used-percent", "12.5")
	h.Set("x-codex-primary-window-minutes", "300")
	h.Set("x-codex-primary-reset-at", "2000000000")
	h.Set("x-codex-secondary-used-percent", "100")
	h.Set("x-codex-secondary-window-minutes", "10080")
	a.limitHeaders(h)

	q := a
	if q.FiveHour.Remaining != 87.5 || q.FiveHour.Reset.Unix() != 2000000000 || q.Weekly.Seen.IsZero() || q.Weekly.Remaining != 0 {
		t.Fatal(q)
	}

	h.Set("x-codex-primary-used-percent", "NaN")
	h.Set("x-codex-secondary-used-percent", "-1")
	a.limitHeaders(h)

	if a != q {
		t.Fatal("bad data replaced limits")
	}

	stream := `data: {"type":"codex.rate_limits","rate_limits":{"primary":{"window_minutes":10080,"used_percent":33},"secondary":{"window_minutes":300,"used_percent":0}}}

data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}}`
	if _, err := a.streamResponses(strings.NewReader(stream), true, nil); err != nil {
		t.Fatal(err)
	}

	if q := a; q.FiveHour.Remaining != 100 || q.Weekly.Remaining != 67 {
		t.Fatal(q)
	}

	client := New(Model{ChatGPT: true}, nil, "")
	client.mergeLimits(a)
	client.ClearLimits()

	if client.Limits() != (Limits{}) {
		t.Fatal("limits not cleared")
	}
}
