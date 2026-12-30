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
	"math"
	"time"
)

// Usage includes counters reported on rejected responses. A missing counter is not a measured zero.
type Usage struct {
	Standard                        TierUsage `json:",omitzero"`
	Extended                        TierUsage `json:",omitzero"`
	Misses, Drops                   int
	Requests, Input, Output, Cached int
	Complete, CacheKnown, CostKnown bool
	Cost                            float64
	ReferenceCost                   bool `json:",omitempty"`
	CacheWrite                      int  `json:",omitempty"`
}

// Only requests with known tariff boundaries enter these counters. Do not
// infer a tier from a session total or reprice undated historical balances.
type TierUsage struct {
	Requests, Input, Cached, Output int
	Cost                            float64
	CacheKnown, CostKnown           bool
}

func (t *TierUsage) add(v TierUsage) {
	if v.Requests == 0 {
		return
	}

	if t.Requests == 0 {
		*t = v
		return
	}

	t.Requests += v.Requests
	t.Input += v.Input
	t.Output += v.Output
	t.Cached += v.Cached
	t.Cost += v.Cost
	t.CacheKnown = t.CacheKnown && v.CacheKnown
	t.CostKnown = t.CostKnown && v.CostKnown
}

func (p *Prices) rate(input int) *Prices {
	if p != nil && p.Long != nil && input > p.Above {
		return p.Long
	}

	return p
}

func measure(m completion, p *Prices) Usage {
	u := Usage{Requests: 1, Input: m.promptTokens, Output: m.completionTokens, Complete: m.measured, CacheWrite: m.cacheWrite}
	if m.cached != nil {
		u.CacheKnown = true
		u.Cached = *m.cached
	}

	base := p
	p = p.rate(u.Input)

	if p != nil && (u.CacheWrite == 0 || p.CacheWrite != nil && validRate(*p.CacheWrite)) && u.Complete && u.CacheKnown && p.Input > 0 && p.Output > 0 && validRate(p.Input) && validRate(p.Output) && (u.Cached == 0 || p.Cached != nil && validRate(*p.Cached)) {
		u.Cost = float64(u.Input-u.Cached-u.CacheWrite)*p.Input + float64(u.Output)*p.Output
		if u.Cached > 0 {
			u.Cost += float64(u.Cached) * (*p.Cached)
		}

		if u.CacheWrite > 0 {
			u.Cost += float64(u.CacheWrite) * (*p.CacheWrite)
		}

		u.Cost /= 1e6
		u.CostKnown = validRate(u.Cost)

		u.ReferenceCost = u.CostKnown && p.Reference
		if !u.CostKnown {
			u.Cost = 0
		}
	}

	if u.Complete && base != nil && base.Long != nil && base.Above > 0 {
		tier := TierUsage{Requests: 1, Input: u.Input, Cached: u.Cached, Output: u.Output, Cost: u.Cost, CostKnown: u.CostKnown, CacheKnown: u.CacheKnown}
		if p == base {
			u.Standard = tier
		} else {
			u.Extended = tier
		}
	}

	return u
}

// completionUsage includes failed stream attempts without treating missing usage as zero.
func completionUsage(reply completion, prices *Prices, success bool) Usage {
	var usage Usage
	for _, attempt := range reply.prior {
		usage.add(measure(attempt, prices))
	}

	if success || reply.reported() || reply.streamed || len(reply.prior) > 0 {
		usage.add(measure(reply, prices))
	}

	return usage
}

func validRate(n float64) bool { return n >= 0 && !math.IsNaN(n) && !math.IsInf(n, 0) }

func (u *Usage) add(v Usage) {
	if v.Requests == 0 {
		return
	}

	if u.Requests == 0 {
		*u = v
		return
	}

	u.Standard.add(v.Standard)
	u.Extended.add(v.Extended)
	u.Misses += v.Misses
	u.Drops += v.Drops
	u.Requests += v.Requests
	u.Input += v.Input
	u.Output += v.Output
	u.Cached += v.Cached
	u.CacheWrite += v.CacheWrite
	u.Cost += v.Cost
	u.Complete = u.Complete && v.Complete
	u.CacheKnown = u.CacheKnown && v.CacheKnown
	u.CostKnown = u.CostKnown && v.CostKnown
	u.ReferenceCost = u.ReferenceCost || v.ReferenceCost
}

// ReplyStats records the displayed counters at the time an answer was saved.
// These fields are local journal metadata and never go to a provider.
type ReplyStats struct {
	Elapsed time.Duration `json:"elapsed"`
	Request Usage         `json:"request"`
	Turn    Usage         `json:"turn"`
}

// Stats is a small read-only snapshot, independent of the journal representation.
type Stats struct {
	LastAlert                       *CacheAlert
	Request, Turn, Total, Refreshes Usage
	Cache                           CacheSample
	LastHit                         time.Time
	Prefix                          PrefixReport
}

func (a *Agent) Stats() Stats {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	s := a.session

	return Stats{LastAlert: s.LastAlert, Request: a.lastRequest, Turn: a.usage, Total: s.Total, Refreshes: s.Refreshes, Cache: s.Cache, LastHit: s.LastHit, Prefix: a.report}
}

func (a *Agent) Effort() string { return a.model.Reasoning }

// SumUsage preserves unknown usage and pricing when any member lacks counters.
func SumUsage(values []Usage) Usage {
	var total Usage
	for _, v := range values {
		total.add(v)
	}

	return total
}

func (a *Agent) resetUsage() {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	a.usage = Usage{}
	a.lastRequest = Usage{}
	a.requestUsage = nil
	a.alerts = nil
}

func (a *Agent) account(reply completion, compareCache bool) {
	u := measure(reply, a.model.Prices)
	if compareCache {
		a.observeCache(reply, &u)
	}

	a.lastRequest = u
	a.requestUsage = append(a.requestUsage, u)
	a.usage.add(u)
	a.session.LastTurn = a.usage
	a.track(u, false)
}

func (a *Agent) record(reply completion) {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()

	a.account(reply, true)
	// Estimate only missing counters. Never bill an estimate.
	input, output := reply.promptTokens, reply.completionTokens
	if !reply.measured {
		if !reply.inputKnown && input == 0 {
			input = a.projected
		}

		if !reply.outputKnown && output == 0 {
			output = estimateTokens([]message{reply.message})
		}
	}

	a.session.Estimated = !reply.measured
	a.session.PromptTokens = reply.promptTokens
	a.session.ContextTokens = input + output
	a.projected = 0
}
