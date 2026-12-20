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

package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/agent"

	tea "github.com/charmbracelet/bubbletea"
)

type idleCheck time.Time

func checkIdle() tea.Cmd {
	return tea.Tick(15*time.Second, func(now time.Time) tea.Msg { return idleCheck(now) })
}

func (c *chat) warnIdle(now time.Time) {
	if c.cancel != nil {
		return
	}

	last := c.session.Cache

	after := 5 * time.Minute
	if c.agent.Retention() == "24h" {
		after = 24 * time.Hour
	}

	if d := c.cfg.Cache.WarnAfter; d != nil {
		after = *d
	}

	if d := c.cfg.Models[c.session.Alias].CacheWarnAfter; d != nil {
		after = *d
	}

	if last.At.Equal(c.warned) || !last.IdleWarning(now, after) {
		return
	}

	c.warned = last.At
	_, plan := c.agent.CachePlan(now)

	reason, _, _ := strings.Cut(plan, " · ")
	if c.hasDraft() && (reason == "refresh window passed" || strings.HasPrefix(reason, "next in")) {
		reason = "draft pending"
	}

	status := "keepalive skipped: " + reason
	if strings.HasPrefix(reason, "next in") {
		status = "keepalive " + reason
	}

	c.message("!", fmt.Sprintf("Cache may have expired · idle %s · last hit %.0f%% · %s", now.Sub(last.At).Truncate(time.Second), 100*last.Hit(), status))
}

func (c *chat) cacheAlerts() {
	for _, event := range c.agent.CacheAlerts() {
		s := event.After

		label := "Cache drop"
		if s.Read == 0 {
			label = "Cache miss"
		}

		c.message("!", fmt.Sprintf("%s · %.1f%% → %.1f%% · %s fresh / %s input", label, 100*event.Before.Hit(), 100*s.Hit(), tokenCount(s.Input-s.Read), tokenCount(s.Input)))
	}
}

func (c *chat) cacheReport() string {
	s := c.session.Cache
	u := c.session.Total

	last := "Last request · cache data unavailable"
	if s.Input > 0 {
		last = fmt.Sprintf("Last request · %d/%d cached (%.1f%%) · %d uncached input", s.Read, s.Input, 100*s.Hit(), s.Input-s.Read)
	}

	now := time.Now()
	age := func(at time.Time) string {
		if at.IsZero() {
			return "—"
		}

		return now.Sub(at).Round(time.Second).String() + " ago"
	}

	retention := c.agent.Retention()
	if retention == "" || retention == "auto" {
		retention = "provider default"
	} else {
		retention += " requested"
	}

	_, plan := c.agent.CachePlan(now)
	if status, estimate, ok := strings.Cut(plan, " · "); ok && strings.HasPrefix(estimate, "~") {
		plan = status + "\n" + estimate
	}

	lines := []string{"Retention · " + retention, "Keepalive · " + plan, last, "Age · " + age(s.At) + " · last hit · " + age(c.session.LastHit)}
	for _, row := range []struct {
		name  string
		usage agent.Usage
	}{{"Session", u}, {"Of which refreshes", c.session.Refreshes}} {
		v := row.usage
		if v.Requests == 0 {
			continue
		}

		text := fmt.Sprintf("%s · %d requests", row.name, v.Requests)
		if v.Complete {
			text += fmt.Sprintf(" · %d total", v.Input+v.Output)
			if v.CacheKnown {
				text += fmt.Sprintf(" · %d without cache read", v.Input-v.Cached+v.Output)
			}
		} else {
			text += " · incomplete usage"
		}

		if v.CostKnown {
			text += fmt.Sprintf(" · $%.6f", v.Cost)
		}

		lines = append(lines, text)
	}

	lines = append(lines, fmt.Sprintf("Session alerts · %d misses · %d drops", u.Misses, u.Drops), c.session.PrefixReport)

	return strings.TrimSpace(strings.Join(lines, "\n"))
}

type refreshResult struct {
	usage agent.Usage
	err   error
}

func (c *chat) hasDraft() bool {
	return c.editor.Value() != "" || c.picker != "" || c.editIndex != 0 || c.pasting || len(c.images) > 0 || len(c.queue) > 0 || len(c.pending) > 0
}

func (c *chat) refreshIdle(now time.Time) tea.Cmd {
	if c.cancel != nil || c.hasDraft() {
		return nil
	}

	if ok, _ := c.agent.CachePlan(now); !ok {
		return nil
	}

	ctx, cancel := context.WithCancel(c.ctx)
	c.cancel = cancel
	c.stopping = false
	c.refreshing = true
	c.startPrompt = c.session.PromptTokens
	c.started = now

	return func() tea.Msg { u, err := c.agent.RefreshCache(ctx); return refreshResult{u, err} }
}

func (m refreshResult) label() string {
	u := m.usage
	switch {
	case errors.Is(m.err, context.Canceled):
		return "Cache refresh cancelled"
	case m.err != nil:
		return "Cache refresh failed · " + m.err.Error() + tokenStats(u)
	case !u.Complete || !u.CacheKnown || u.Input == 0:
		return "Cache refresh · incomplete counters · stopped" + tokenStats(u)
	case u.Cached == 0:
		return "Cache refresh missed · stopped" + tokenStats(u)
	default:
		return fmt.Sprintf("Cache refresh · %.1f%% hit", 100*float64(u.Cached)/float64(u.Input)) + tokenStats(u)
	}
}
