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
	"fmt"
	"time"

	"github.com/danilrwx/toki/internal/auth"
)

// CachePolicy applies to OpenAI Responses, not arbitrary compatible endpoints.
type CachePolicy struct {
	Retention string         `yaml:"retention"`
	Keepalive *bool          `yaml:"keepalive"`
	After     time.Duration  `yaml:"after"`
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

func (p CachePolicy) DefaultDelay() time.Duration {
	if p.Retention == "24h" {
		return 23 * time.Hour
	}

	return 4 * time.Minute
}

const refreshOutput = 16

// Estimate a single refresh against ONE future cold request. Assume the last
// cached portion is reusable and charge for the latest answer and a small tail.
// Require a 2x margin: the provider does not promise a hit or a next turn.
func (a *Agent) CachePlan(now time.Time) (bool, string) {
	p := a.policy
	if !p.KeepaliveEnabled() {
		return false, "off"
	}

	retention := a.Retention()
	if retention == "" {
		return false, "unsupported provider"
	}

	after := p.After
	if after == 0 {
		after = p.DefaultDelay()
	}

	if !a.canRefresh || len(a.pendingSkills) > 0 {
		return false, "waiting for a new turn"
	}

	s := a.session.Cache
	if s.Input < 4000 || s.Read == 0 || s.At.IsZero() {
		return false, "no substantial cache hit"
	}

	idle := now.Sub(s.At)
	if idle > after+time.Minute {
		return false, "refresh window passed"
	}
	// The extra request always increases total tokens, even on a hit.
	input := s.Input + s.Output + 32
	fresh := input - s.Read + refreshOutput
	cost, benefit := float64(fresh), float64(s.Read)

	estimate := fmt.Sprintf("~%d extra total · ~%d without cache read vs %d reusable", input+refreshOutput, fresh, s.Read)

	if prices := a.model.Prices; prices != nil && prices.Cached != nil && *prices.Cached >= 0 && prices.Input > 0 && prices.Output > 0 {
		cachedRate := *prices.Cached
		cost = (float64(input-s.Read)*prices.Input + float64(s.Read)*cachedRate + refreshOutput*prices.Output) / 1e6
		benefit = float64(s.Read) * (prices.Input - *prices.Cached) / 1e6
		estimate += fmt.Sprintf(" · ~$%.6f vs $%.6f potential saving", cost, benefit)
	} else if !a.provider.ChatGPT {
		return false, "missing API prices · " + estimate
	}

	if !(benefit > 2*cost) {
		return false, "not economical · " + estimate
	}

	return idle >= after, fmt.Sprintf("once after %s · %s", after, estimate)
}

// RefreshCache never appends to history, invokes tools or replaces last-turn usage.
func (a *Agent) RefreshCache(ctx context.Context) (Usage, error) {
	if ok, reason := a.CachePlan(time.Now()); !ok {
		return Usage{}, errors.New(reason)
	}

	a.canRefresh = false

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	reply, err := a.complete(ctx, a.context("Reply only OK."), cacheRefresh, a.remote.Definitions()...)
	if !reply.measured && err != nil {
		return Usage{}, err
	}

	u := measure(reply, a.model.Prices)
	a.usageMu.Lock()
	a.observeCache(reply, &u)
	a.session.Total.add(u)
	a.session.Refreshes.add(u)
	a.usageMu.Unlock()

	return u, errors.Join(err, a.session.save())
}
