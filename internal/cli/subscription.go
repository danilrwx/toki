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
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
)

// A Codex login may belong to another account, so never merge the two sources.
type subscriptionResult struct {
	cancel context.CancelFunc
	row    int
	report string
	limits agent.Limits
	err    error
}

func (c *chat) showUsage() tea.Cmd {
	stats := c.agent.Stats()

	report := usageReport(stats.Total, stats.Turn)
	if !c.cfg.Models[c.agent.Session().Alias].ChatGPT {
		c.add(report)
		return nil
	}

	if native := formatLimits(c.agent.Limits(), time.Now(), limitDetail); native != "" {
		c.add(report + "\n\n" + native)
		return nil
	}

	return c.startLimits(time.Now(), report)
}

func (cfg configFile) refreshLimits() bool {
	return cfg.UI.SubscriptionRefresh == nil || *cfg.UI.SubscriptionRefresh
}

// Piggyback on the idle timer; no extra loop or model request.
func (c *chat) pollLimits(now time.Time, interval time.Duration) tea.Cmd {
	if !c.cfg.refreshLimits() || !c.cfg.Models[c.agent.Session().Alias].ChatGPT || c.checkingLimits != nil || now.Sub(c.lastLimits) < interval {
		return nil
	}

	if formatLimits(c.agent.Limits(), now, limitCompact) != "" {
		return nil
	}

	return c.startLimits(now, "")
}

func (c *chat) startLimits(now time.Time, report string) tea.Cmd {
	msg := c.checkingLimits
	if msg == nil {
		msg = &subscriptionResult{row: -1}
	}
	// A manual /usage during a background check joins the same request.
	if report != "" && msg.row < 0 {
		msg.row = len(c.thread)
		msg.report = report
		c.add(report + "\n\nChecking Codex account limits…")
	}

	if c.checkingLimits != nil {
		return nil
	}

	ctx, cancel := context.WithCancel(c.ctx)
	msg.cancel = cancel
	c.checkingLimits = msg

	read := c.readLimits
	if read == nil {
		read = c.cfg.paths.codexLimits
	}

	c.lastLimits = now

	return func() tea.Msg {
		defer cancel()

		msg.limits, msg.err = read(ctx)

		return msg
	}
}

func (c *chat) stopLimits() {
	if msg := c.checkingLimits; msg != nil {
		msg.cancel()

		if msg.row >= 0 {
			c.thread[msg.row].text = msg.report
			c.reflow()
		}

		c.checkingLimits = nil
	}

	c.lastLimits = time.Time{}
}

func (c *chat) showSubscription(msg *subscriptionResult) {
	if c.checkingLimits != msg {
		return
	}

	c.checkingLimits = nil
	if msg.err == nil {
		c.codexLimits = msg.limits
	}

	if msg.row < 0 {
		return
	}

	label := formatLimits(msg.limits, time.Now(), limitDetail)
	switch {
	case msg.err != nil:
		label = "Subscription · " + msg.err.Error()
	case label == "":
		label = "Subscription · no current 5h or weekly quota from Codex CLI"
	default:
		label = "Codex CLI account · may differ from Toki\n" + label
	}

	c.thread[msg.row].text = msg.report + "\n\n" + label
	c.reflow()
}
