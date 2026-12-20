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
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"time"
)

// Quotas are account state, not session history. Never persist headers or
// infer a subscription allowance from token usage or API rate limits.
type Quota struct {
	Remaining float64
	Reset     time.Time
	Seen      time.Time
}

type Limits struct{ FiveHour, Weekly Quota }

func (a *Agent) Limits() Limits {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	return a.limits
}

func (a *Agent) ClearLimits() {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	a.limits = Limits{}
}

func (a *Agent) mergeLimits(l Limits) {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	if !l.FiveHour.Seen.IsZero() {
		a.limits.FiveHour = l.FiveHour
	}

	if !l.Weekly.Seen.IsZero() {
		a.limits.Weekly = l.Weekly
	}
}

func (limits *Limits) Observe(minutes int, used float64, reset int64) {
	if used < 0 || used > 100 || math.IsNaN(used) {
		return
	}

	q := Quota{Remaining: 100 - used, Seen: time.Now()}
	if reset > 0 {
		q.Reset = time.Unix(reset, 0)
	}

	switch minutes {
	case 300:
		limits.FiveHour = q
	case 10080:
		limits.Weekly = q
	}
}

func (a *Limits) limitHeaders(h http.Header) {
	for _, prefix := range []string{"X-Codex-Primary-", "X-Codex-Secondary-"} {
		used, err := strconv.ParseFloat(h.Get(prefix+"Used-Percent"), 64)
		if err != nil {
			continue
		}

		minutes, _ := strconv.Atoi(h.Get(prefix + "Window-Minutes"))

		reset, _ := strconv.ParseInt(h.Get(prefix+"Reset-At"), 10, 64)
		if reset == 0 {
			if seconds, err := strconv.ParseInt(h.Get(prefix+"Reset-After-Seconds"), 10, 64); err == nil && seconds > 0 && seconds <= 7*24*3600 {
				reset = time.Now().Unix() + seconds
			}
		}

		a.Observe(minutes, used, reset)
	}
}

func (a *Limits) limitEvent(data []byte) {
	type window struct {
		Minutes int      `json:"window_minutes"`
		Used    *float64 `json:"used_percent"`
		Reset   int64    `json:"reset_at"`
	}

	var event struct {
		Limits struct{ Primary, Secondary window } `json:"rate_limits"`
	}
	if json.Unmarshal(data, &event) != nil {
		return
	}

	for _, w := range []window{event.Limits.Primary, event.Limits.Secondary} {
		if w.Used != nil {
			a.Observe(w.Minutes, *w.Used, w.Reset)
		}
	}
}
