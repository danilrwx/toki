package cli

import (
	"fmt"
	"strings"
	"time"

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
	if d := c.cfg.Models[c.session.Alias].CacheWarnAfter; d != nil {
		after = *d
	}

	if last.At.Equal(c.warned) || !last.IdleWarning(now, after) {
		return
	}

	c.warned = last.At
	c.message("!", fmt.Sprintf("Cache may have expired · idle %s · last hit %.0f%%", now.Sub(last.At).Truncate(time.Second), 100*last.Hit()))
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
		last = fmt.Sprintf("Last request · %d/%d cached (%.1f%%) · %d fresh input", s.Read, s.Input, 100*s.Hit(), s.Input-s.Read)
	}

	return strings.TrimSpace(fmt.Sprintf("%s\nSession alerts · %d misses · %d drops\n%s", last, u.Misses, u.Drops, c.session.PrefixReport))
}
