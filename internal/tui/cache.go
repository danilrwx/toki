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

package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

type idleCheck time.Time

func checkIdle() tea.Cmd {
	return tea.Tick(15*time.Second, func(now time.Time) tea.Msg { return idleCheck(now) })
}

func (c *chat) cacheIdle(now time.Time) bool {
	if c.appearance.HideCacheAlerts || c.cancel != nil {
		return false
	}

	return c.agent.Stats().Cache.IdleWarning(now, c.agent.CacheWarningDelay())
}

func (c *chat) cacheAlerts() {
	for _, event := range c.agent.CacheAlerts() {
		if !c.appearance.HideCacheAlerts && !event.ExpectedChange() {
			c.message("!", cacheAlertLabel(event))
		}
	}
}

func (c *chat) finishRefresh(m refreshResult) {
	// Drain refresh alerts only once the final error and counters are known.
	events := c.agent.CacheAlerts()

	u := m.usage
	if m.err != nil || !u.Complete || !u.CacheKnown || u.Input == 0 {
		if m.err != nil || !c.appearance.HideRefresh {
			c.message("stats", m.label())
		}

		return
	}

	for _, e := range events {
		if !c.appearance.HideCacheAlerts && !e.ExpectedChange() {
			c.message("!", cacheAlertLabel(e))
			return
		}
	}

	if u.Cached == 0 && !c.appearance.HideRefresh {
		c.message("stats", m.label())
	}
}

func cacheAlertLabel(event agent.CacheAlert) string {
	s := event.After

	label := "Cache drop"
	if s.Read == 0 {
		label = "Cache miss"
	}

	if event.Refresh {
		label += " (keepalive)"
	}

	gap := ""
	if event.Gap > 0 {
		gap = " · gap " + event.Gap.Round(time.Second).String()
	}

	if event.Before.Refresh {
		gap += " · previous: keepalive"
	}

	if event.Refresh && s.Read == 0 {
		label += " · stopped"
	}

	return fmt.Sprintf("%s #%d · %.1f%% → %.1f%% · %s uncached\nCached %d → %d%s · %s", label, event.Request, 100*event.Before.Hit(), 100*s.Hit(), terminal.TokenCount(s.Input-s.Read), event.Before.Read, s.Read, gap, cacheDiagnosis(event))
}

func cacheDiagnosis(event agent.CacheAlert) string {
	p := event.Prefix

	var changes []string
	if p.DirectoryChanged {
		changes = append(changes, "working directory")
	}

	if p.Compacted {
		changes = append(changes, "history (context compacted)")
	}

	if !p.Known || p.First {
		if len(changes) > 0 {
			return "Changed: " + strings.Join(changes, ", ") + " · prefix unavailable"
		}

		return "Previous prefix unavailable · cause unknown"
	}

	if !p.Tools {
		names := []string{}
		for _, name := range p.Added {
			names = append(names, "+"+name)
		}

		for _, name := range p.Removed {
			names = append(names, "-"+name)
		}

		if len(names) == 0 {
			changes = append(changes, "tool definitions or order")
		} else {
			changes = append(changes, "tools "+strings.Join(names, " "))
		}
	}

	if p.ChoiceChanged {
		changes = append(changes, "tool choice")
	}

	if !p.Model {
		changes = append(changes, "model or effort")
	}

	if !p.Instructions {
		changes = append(changes, "instructions")
	}

	if !p.Key {
		changes = append(changes, "cache key")
	}

	if !p.Compacted && !p.AppendOnly {
		changes = append(changes, "history")
	}

	if len(changes) == 0 {
		if event.LongGap {
			return "Local prefix stable · cache likely expired"
		}

		return "Local prefix stable · likely provider-side"
	}

	return "Changed: " + strings.Join(changes, ", ")
}

func (c *chat) cacheReport() string {
	stats := c.agent.Stats()
	s, u := stats.Cache, stats.Total

	last := terminal.Dim.Render("Last request · ") + "cache data unavailable"
	if s.Input > 0 {
		last = terminal.Dim.Render("Last request · ") + ink(green, fmt.Sprintf("%d/%d cached (%.1f%%)", s.Read, s.Input, 100*s.Hit())) + fmt.Sprintf(" · %d uncached input", s.Input-s.Read)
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

	info := planStatus(plan, now)
	if plan.Total > 0 {
		info += fmt.Sprintf("\n~%d total · ~%d without cache read · ", plan.Total, plan.Uncached)
		if plan.USD {
			info += ink(gold, fmt.Sprintf("~$%.6f next · $%.6f spent / $%.6f budget", plan.Cost, plan.Spent, plan.Budget))
		} else {
			info += fmt.Sprintf("%d spent / %d budget", int(plan.Spent), int(plan.Budget))
		}
	}

	lines := []string{terminal.Dim.Render("Retention · ") + retention + " · expiration unknown", terminal.Dim.Render("Keepalive · ") + info, last, terminal.Dim.Render("Age · ") + age(s.At) + terminal.Dim.Render(" · last hit · ") + age(stats.LastHit)}
	for _, row := range []struct {
		name  string
		usage agent.Usage
	}{{"Session", u}, {"Of which refreshes", stats.Refreshes}} {
		v := row.usage
		if v.Requests == 0 {
			continue
		}

		text := terminal.Dim.Render(row.name+" · ") + fmt.Sprintf("%d requests", v.Requests)
		if v.Complete {
			text += fmt.Sprintf(" · %d total", v.Input+v.Output)
			if v.CacheKnown {
				text += fmt.Sprintf(" · %d without cache read", v.Input-v.Cached+v.Output)
			}
		} else {
			text += " · incomplete usage"
		}

		if v.CostKnown {
			text += " · " + ink(gold, fmt.Sprintf("$%.6f", v.Cost))
		}

		lines = append(lines, text)
	}

	lines = append(lines, fmt.Sprintf("Cache losses · %d misses · %d drops", u.Misses, u.Drops), prefixLabel(stats.Prefix))

	if stats.LastAlert != nil {
		lines = append(lines, "Last cache loss · "+age(stats.LastAlert.After.At), cacheAlertLabel(*stats.LastAlert))
	}

	return strings.TrimSpace(strings.Join(lines, "\n"))
}

type refreshResult struct {
	usage agent.Usage
	err   error
}

func (c *chat) hasDraft() bool {
	return c.look != nil || c.statsPanel != nil || c.editor.Value() != "" || c.picker != "" || c.editIndex != 0 || c.pasting || len(c.images) > 0 || len(c.queue) > 0 || c.steer.Len() > 0 || (c.queueDraft != nil || len(c.recovered) > 0) || c.queuePicker != nil
}

func (c *chat) refreshIdle(now time.Time) tea.Cmd {
	if c.cancel != nil || c.hasDraft() {
		return nil
	}

	if ok, _ := c.agent.CachePlan(now); !ok {
		return nil
	}

	a := c.agent

	return c.begin(refreshingCache, func(ctx context.Context) tea.Msg { u, err := a.RefreshCache(ctx); return refreshResult{u, err} })
}

func (m refreshResult) label() string {
	u := m.usage
	switch {
	case errors.Is(m.err, context.Canceled):
		return "Cache refresh cancelled"
	case m.err != nil:
		return "Cache refresh failed · " + terminal.RequestError(m.err).Error() + tokenStats(u)
	case !u.Complete || !u.CacheKnown || u.Input == 0:
		return "Cache refresh · incomplete counters · stopped" + tokenStats(u)
	case u.Cached == 0:
		return "Cache refresh missed · stopped" + tokenStats(u)
	default:
		return fmt.Sprintf("Cache refresh · %.1f%% hit", 100*float64(u.Cached)/float64(u.Input)) + tokenStats(u)
	}
}

func planStatus(plan agent.CacheDecision, now time.Time) string {
	switch plan.Reason {
	case agent.CacheScheduled:
		return fmt.Sprintf("next in %s", max(0, plan.Next.Sub(now)).Round(time.Second))
	case agent.CacheIdleLimit:
		return "idle limit · " + plan.Limit.String()
	case agent.CacheOff:
		return "off"
	case agent.CacheUnsupported:
		return "unsupported provider"
	case agent.CacheWaiting:
		return "waiting for a new turn"
	case agent.CacheSkills:
		return "pending skill changes"
	case agent.CacheNoHit:
		return "no substantial cache hit"
	case agent.CacheStandardLimit:
		return "extended context disabled"
	case agent.CacheUnpriced:
		return "missing API prices"
	case agent.CacheExpensive:
		return "not economical"
	case agent.CacheLate:
		return "refresh window passed"
	case agent.CacheCancelled:
		return "cancelled"
	case agent.CacheFailed:
		return "refresh failed"
	case agent.CacheUnknown:
		return "missing refresh counters"
	case agent.CacheMissed:
		return "refresh missed"
	default:
		return "unknown"
	}
}

func prefixLabel(p agent.PrefixReport) string {
	if !p.Known {
		return ""
	}

	if p.First {
		return "Prefix · first request in this process"
	}

	state := func(same bool) string {
		if same {
			return "stable"
		}

		return "changed"
	}

	mode := "changed"
	if p.AppendOnly {
		mode = "append-only"
	}

	if p.ChoiceChanged {
		mode += "\nChanged: tool choice"
	}

	return "Prefix · model " + state(p.Model) + " · instructions " + state(p.Instructions) + " · tools " + state(p.Tools) + " · key " + state(p.Key) + " · history " + mode
}
