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

// Usage includes counters reported on rejected responses. A missing counter is not a measured zero.
type Usage struct {
	Misses, Drops                   int
	Requests, Input, Output, Cached int
	Complete, CacheKnown, CostKnown bool
	Cost                            float64
}

func measure(m completion, p *Prices) Usage {
	u := Usage{Requests: 1, Input: m.promptTokens, Output: m.completionTokens, Complete: m.measured}
	if m.cached != nil {
		u.CacheKnown = true
		u.Cached = *m.cached
	}

	if p != nil && u.Complete && u.CacheKnown && p.Input > 0 && p.Output > 0 && (u.Cached == 0 || p.Cached != nil && *p.Cached >= 0) {
		u.Cost = float64(u.Input-u.Cached)*p.Input + float64(u.Output)*p.Output
		if u.Cached > 0 {
			u.Cost += float64(u.Cached) * (*p.Cached)
		}

		u.Cost /= 1e6
		u.CostKnown = true
	}

	return u
}

func (u *Usage) add(v Usage) {
	if v.Requests == 0 {
		return
	}

	if u.Requests == 0 {
		*u = v
		return
	}

	u.Misses += v.Misses
	u.Drops += v.Drops
	u.Requests += v.Requests
	u.Input += v.Input
	u.Output += v.Output
	u.Cached += v.Cached
	u.Cost += v.Cost
	u.Complete = u.Complete && v.Complete
	u.CacheKnown = u.CacheKnown && v.CacheKnown
	u.CostKnown = u.CostKnown && v.CostKnown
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
