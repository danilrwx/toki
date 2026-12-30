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
	"errors"
	"time"

	"github.com/danilrwx/toki/internal/auth"
)

// CachePolicy applies to OpenAI Responses, not arbitrary compatible endpoints.
type CachePolicy struct {
	Retention string         `yaml:"retention"`
	Keepalive *bool          `yaml:"keepalive"`
	After     time.Duration  `yaml:"after"`
	MaxIdle   time.Duration  `yaml:"max_idle"`
	WarnAfter *time.Duration `yaml:"warn_after"`
}

func (p CachePolicy) KeepaliveEnabled() bool { return p.Keepalive == nil || *p.Keepalive }

func (p CachePolicy) Validate() error {
	switch p.Retention {
	case "", "24h", "in-memory", "auto":
	default:
		return errors.New("cache.retention: expected 24h, in-memory or auto")
	}

	if p.After != 0 && (p.After < time.Minute || p.After >= 24*time.Hour) {
		return errors.New("cache.after: expected 1m to less than 24h")
	}

	if p.MaxIdle < 0 || p.MaxIdle > 24*time.Hour {
		return errors.New("cache.max_idle: expected a duration up to 24h")
	}

	if p.WarnAfter != nil && *p.WarnAfter < 0 {
		return errors.New("cache.warn_after: expected a nonnegative duration")
	}

	return nil
}

func (a *Agent) SetCachePolicy(p CachePolicy) { a.policy = p }

func (a *Agent) Retention() string {
	m := a.provider
	if !m.Responses || (m.Provider != "openai-api" && m.URL != auth.OpenAI+"/responses") {
		return ""
	}

	if a.policy.Retention == "" {
		return "auto"
	}

	return a.policy.Retention
}

func (a *Agent) CacheWarningDelay() time.Duration {
	if d := a.model.CacheWarnAfter; d != nil {
		return *d
	}

	if d := a.policy.WarnAfter; d != nil {
		return *d
	}

	if a.Retention() == "24h" {
		return 24 * time.Hour
	}

	return 5 * time.Minute
}

func (p CachePolicy) DefaultDelay() time.Duration {
	if p.Retention == "24h" {
		return 23 * time.Hour
	}

	return 4 * time.Minute
}

const refreshOutput = 16

type CacheReason uint8

const (
	CacheScheduled CacheReason = iota
	CacheOff
	CacheUnsupported
	CacheWaiting
	CacheSkills
	CacheNoHit
	CacheIdleLimit
	CacheStandardLimit
	CacheUnpriced
	CacheExpensive
	CacheLate
	CacheCancelled
	CacheFailed
	CacheUnknown
	CacheMissed
)

type CacheDecision struct {
	Reason              CacheReason
	Next                time.Time
	Limit               time.Duration
	Total, Uncached     int
	USD                 bool
	Cost, Spent, Budget float64
}

// A single future cold request sets the budget for the entire idle period.
// This state is not persisted: merely opening a chat must not start requests.
type idleBudget struct {
	ready                bool
	persistent, delegate bool
	before               int
	first                CacheSample
	spent                Usage
	stopped              CacheReason
}

func (a *Agent) CachePlan(now time.Time) (bool, CacheDecision) {
	p := a.policy
	if !p.KeepaliveEnabled() {
		return false, CacheDecision{Reason: CacheOff}
	}

	if a.Retention() == "" {
		return false, CacheDecision{Reason: CacheUnsupported}
	}

	if a.idle.stopped != CacheScheduled {
		return false, CacheDecision{Reason: a.idle.stopped}
	}

	if !a.idle.ready {
		return false, CacheDecision{Reason: CacheWaiting}
	}

	if len(a.pendingSkills) > 0 {
		return false, CacheDecision{Reason: CacheSkills}
	}

	s := a.session.Cache
	if s.Input < 4000 || s.Read == 0 || s.At.IsZero() {
		return false, CacheDecision{Reason: CacheNoHit}
	}

	after := p.After
	if after == 0 {
		after = p.DefaultDelay()
	}

	limit := p.MaxIdle
	if limit == 0 {
		limit = min(24*time.Hour, max(30*time.Minute, after+time.Minute))
	}

	first := a.idle.first
	if first.At.IsZero() {
		first = s
	}

	deadline := first.At.Add(limit)

	due := s.At.Add(after)
	if !now.Before(deadline) || !due.Before(deadline) {
		return false, CacheDecision{Reason: CacheIdleLimit, Limit: limit}
	}

	// The first refresh includes the last assistant reply. Later ones repeat
	// exactly the same input; refresh replies never join the transcript.
	input := s.Input

	spent := a.idle.spent
	if spent.Requests == 0 {
		input += s.Output + 32
	}

	if a.contextPolicy.exceedsStandard(input) {
		return false, CacheDecision{Reason: CacheStandardLimit}
	}

	fresh := input - s.Read + refreshOutput
	reusable := min(first.Read, s.Read)
	cost, benefit := float64(fresh), float64(reusable)
	used := float64(spent.Input - spent.Cached + spent.Output)
	plan := CacheDecision{Total: input + refreshOutput, Uncached: fresh, Next: due}

	if prices := a.model.Prices.rate(input); prices != nil && !prices.Reference && prices.Cached != nil && *prices.Cached >= 0 && prices.Input > 0 && prices.Output > 0 {
		cachedRate := *prices.Cached
		cost = (float64(input-s.Read)*prices.Input + float64(s.Read)*cachedRate + refreshOutput*prices.Output) / 1e6
		benefit = float64(reusable) * (prices.Input - cachedRate) / 1e6
		used = spent.Cost
		plan.USD = true
	} else if !a.provider.ChatGPT {
		return false, CacheDecision{Reason: CacheUnpriced}
	}

	plan.Cost, plan.Spent, plan.Budget = cost, used, max(0, benefit/2)
	if !(benefit > 2*(used+cost)) {
		plan.Reason = CacheExpensive
		return false, plan
	}

	if now.After(due.Add(time.Minute)) {
		return false, CacheDecision{Reason: CacheLate}
	}

	return !now.Before(due), plan
}

// RefreshCache never appends to history, invokes tools or replaces last-turn usage.
func (a *Agent) RefreshCache(ctx context.Context) (Usage, error) {
	if ok, _ := a.CachePlan(a.clock()); !ok {
		return Usage{}, errors.New("cache refresh not due")
	}

	if a.idle.first.At.IsZero() {
		a.idle.first = a.session.Cache
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	history := a.context("Reply only OK.")
	if a.idle.persistent {
		history = a.session.persistentHistory(history, a.idle.before)
	}

	remote := a.turnTools()
	defs := a.turnDefinitions(remote, a.idle.delegate)
	reply, err := a.complete(ctx, history, cacheRefresh, defs, nil)

	var u Usage
	if reply.reported() || err == nil {
		u = measure(reply, a.model.Prices)
		a.usageMu.Lock()
		a.observeCache(reply, &u)
		a.track(u, true)
		a.session.Refreshes.add(u)
		a.idle.spent.add(u)
		a.usageMu.Unlock()
	}

	a.session.noteFailure("Cache refresh · ", err)

	if u.Requests > 0 || err != nil && !errors.Is(err, context.Canceled) {
		err = errors.Join(err, a.session.save())
	}

	switch {
	case errors.Is(err, context.Canceled):
		a.idle.stopped = CacheCancelled
	case err != nil:
		a.idle.stopped = CacheFailed
	case !u.Complete || !u.CacheKnown:
		a.idle.stopped = CacheUnknown
	case u.Cached == 0:
		a.idle.stopped = CacheMissed
	}

	return u, err
}
