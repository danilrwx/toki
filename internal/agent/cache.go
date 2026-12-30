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

import "time"

// CacheSample describes one provider response, not the sum over a turn.
type CacheSample struct {
	Refresh          bool      `json:"refresh,omitempty"`
	DirectoryChanged bool      `json:"directory_changed,omitempty"`
	Projection       int       `json:"projection,omitempty"` // Compactions + 1; zero in older sessions.
	Output           int       `json:"output,omitempty"`
	At               time.Time `json:"at"`
	Input            int       `json:"input"`
	Read             int       `json:"read"`
}

func (s CacheSample) Hit() float64 {
	if s.Input <= 0 {
		return 0
	}

	return float64(s.Read) / float64(s.Input)
}

func (s CacheSample) IdleWarning(now time.Time, after time.Duration) bool {
	return !s.DirectoryChanged && after > 0 && s.Input >= 4000 && s.Read > 0 && !s.At.IsZero() && now.Sub(s.At) >= after
}

type CacheAlert struct {
	Before, After CacheSample
	LongGap       bool          `json:",omitempty"`
	Gap           time.Duration `json:",omitempty"`
	Request       int
	Prefix        PrefixReport
	Refresh       bool
}

// Growing input can dilute the hit rate without losing any cached tokens.
// Require an absolute loss for partial drops, but report any transition to zero
// on a substantial prompt. The provider does not report why reuse changed.
func (s CacheSample) dropFrom(prev CacheSample) bool {
	if s.Input < 4000 || prev.Read <= 0 {
		return false
	}

	if s.Read == 0 {
		return true
	}

	return prev.Read-s.Read >= 2048 && s.Hit() < 0.5 && prev.Hit()-s.Hit() >= 0.35-1e-12
}

// Called under usageMu. An unmeasured response breaks the comparison chain.
func (a *Agent) observeCache(m completion, u *Usage) {
	// Side requests contribute to totals but must not advance either baseline.
	prev := a.session.Cache
	m.report.DirectoryChanged = prev.DirectoryChanged

	m.report.Compacted = prev.Projection > 0 && prev.Projection <= a.session.Compactions
	if m.report.Known {
		a.prefix = m.prefix
	} else {
		a.prefix = prefixState{}
	}

	a.report = m.report

	a.session.Cache = CacheSample{}

	if m.cached == nil || m.promptTokens <= 0 {
		return
	}

	a.session.Cache = CacheSample{Refresh: m.refresh, Projection: a.session.Compactions + 1, Output: m.completionTokens, At: a.clock(), Input: m.promptTokens, Read: *m.cached}
	if a.session.Cache.Read > 0 {
		a.session.LastHit = a.session.Cache.At
	}

	if a.session.Cache.dropFrom(prev) {
		event := CacheAlert{Before: prev, After: a.session.Cache, Request: a.session.Total.Requests + 1, Prefix: m.report, Refresh: m.refresh}
		if m.started.After(prev.At) && !prev.At.IsZero() {
			event.Gap = m.started.Sub(prev.At)
			// Keep the original diagnosis across model and policy changes.
			after := a.CacheWarningDelay()
			event.LongGap = after > 0 && event.Gap >= after
		}

		a.session.LastAlert = &event

		a.alerts = append(a.alerts, event)
		if a.session.Cache.Read == 0 {
			u.Misses++
		} else {
			u.Drops++
		}
	}
}

// Keep expected changes in the session diagnostics without interrupting the user.
func (e CacheAlert) ExpectedChange() bool {
	p := e.Prefix
	return p.DirectoryChanged || p.Compacted || (p.Known && !p.First && (!p.Instructions || !p.Model))
}

func (a *Agent) CacheAlerts() []CacheAlert {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	events := a.alerts
	a.alerts = nil

	return events
}
