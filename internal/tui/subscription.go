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
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
)

// Results are accepted only while the original profile check is active.
type subscriptionResult struct {
	cancel context.CancelFunc
	card   *statusCard
	limits agent.Limits
	err    error
}

// Piggyback on the idle timer; no extra loop or model request.
func (c *chat) pollLimits(now time.Time, interval time.Duration) tea.Cmd {
	if !c.cfg.RefreshLimits() || !c.cfg.Models[c.agent.Session().Alias].ChatGPT || c.checkingLimits != nil || now.Sub(c.lastLimits) < interval {
		return nil
	}

	if formatLimits(c.agent.Limits(), now, limitCompact) != "" {
		return nil
	}

	return c.startLimits(now, nil)
}

func (c *chat) startLimits(now time.Time, card *statusCard) tea.Cmd {
	read := c.readLimits
	if read == nil {
		model := c.cfg.Models[c.agent.Session().Alias]
		read = model.SubscriptionReader(c.cfg.Providers[model.Provider].Profile(model.Provider))
	}

	if read == nil {
		if card != nil {
			card.notice = "No current limits reported by this profile"
		}

		return nil
	}

	msg := c.checkingLimits
	if msg == nil {
		msg = &subscriptionResult{}
	}
	// A manual /status during a background check joins the same request.
	if card != nil {
		msg.card = card
		card.source = "OpenAI Codex"
		card.notice = "Checking limits…"
	}

	if c.checkingLimits != nil {
		return nil
	}

	ctx, cancel := context.WithCancel(c.ctx)
	msg.cancel = cancel
	c.checkingLimits = msg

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

		if msg.card != nil {
			msg.card.notice = "Check cancelled"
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

	if msg.card == nil {
		return
	}

	card := msg.card
	card.at = time.Now()
	card.limits = msg.limits
	card.source = "OpenAI Codex"

	card.notice = ""
	if msg.err != nil {
		card.notice = msg.err.Error()
	} else if len(quotaWindows(msg.limits, card.at)) == 0 {
		card.notice = "No current 5h or weekly quota"
	}
}
