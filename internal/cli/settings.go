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
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const settingsPrefix = "/settings "

var settingLabels = map[string]string{
	"model": "Model", "effort": "Reasoning effort", "mouse": "Mouse scrolling", "bash": "Show Bash commands", "retention": "Cache retention", "keepalive": "Cache keepalive", "after": "Keepalive delay", "environment": "Bash environment",
	"welcome": "Welcome screen", "updates": "Automatic updates", "quota": "Subscription refresh", "budget": "Context budget",
}

func settingDuration(d time.Duration) string {
	if d == 0 {
		return "auto"
	}

	if d%time.Hour == 0 {
		return strings.TrimSuffix(d.String(), "0m0s")
	}

	if d%time.Minute == 0 {
		return strings.TrimSuffix(d.String(), "0s")
	}

	return d.String()
}

func onOff(on bool) string {
	if on {
		return "on"
	}

	return "off"
}

// Keep settings in the normal command picker, including its search and scroll.
func (c *chat) settingsMenu(query string) {
	cache := c.cfg.Cache
	retention := cmp.Or(cache.Retention, "auto")
	inherit := cmp.Or(c.cfg.Bash.Inherit, "minimal")
	delay := settingDuration(cache.After)
	keep := onOff(cache.KeepaliveEnabled())

	keepLabel := keep
	if keep == "on" {
		keepLabel += " · smart"
	}

	autoDelay := settingDuration(cache.DefaultDelay())

	delayLabel := delay
	if delay == "auto" {
		delayLabel += " (" + autoDelay + ")"
	}

	if keep == "off" {
		delayLabel += " · inactive"
	}

	budget := c.cfg.Context.Budget.String()
	items := []choice{
		{"model", c.agent.Session().Alias},
		{"effort", c.currentEffort()},
		{"mouse", onOff(c.view.MouseWheelEnabled)},
		{"bash", onOff(c.expanded)},
		{"retention", retention},
		{"keepalive", keepLabel},
		{"after", delayLabel},
		{"environment", inherit},
		{"welcome", onOff(c.cfg.welcomeEnabled())},
		{"updates", onOff(c.cfg.updatesEnabled())},
		{"quota", onOff(c.cfg.refreshLimits())},
		{"budget", budget},
	}
	name, q, sub := strings.Cut(query, " ")
	current := ""

	prefix := settingsPrefix
	if sub {
		prefix += name + " "
		query = q

		switch name {
		case "budget":
			current = budget

			items = []choice{{"auto", "Follow the model context window"}, {"off", "Manual /context compact only"}}
			for _, n := range []int{32000, 64000, 128000, 256000, 512000} {
				items = append(items, choice{strconv.Itoa(n), "tokens · may invalidate cached input"})
			}
		case "retention":
			current = retention
			items = []choice{{"auto", "Provider default"}, {"in-memory", "Request in-memory caching"}, {"24h", "Request extended retention"}}
		case "keepalive":
			current = keep
			items = []choice{{"off", "No background requests"}, {"on", "Smart · may use quota or incur charges"}}
		case "after":
			current = delay

			items = []choice{{"auto", autoDelay + " idle · based on retention"}}
			for _, d := range []string{"4m", "10m", "30m", "1h", "23h"} {
				items = append(items, choice{d, "Delay between refresh attempts"})
			}
		case "environment":
			current = inherit
			items = []choice{{"minimal", "Standard variables + allow"}, {"none", "Only allowlisted variables"}, {"all", "Inherit even secrets unless denied"}}
		default:
			return
		}
	}

	if !sub {
		for i := range items {
			items[i].detail = settingLabels[items[i].value] + "  " + items[i].detail
		}
	}

	for _, item := range filter(items, query) {
		if !sub {
			item.detail = strings.TrimPrefix(item.detail, settingLabels[item.value]+"  ")
		}

		if item.value == current {
			item.detail = "✓ " + item.detail

			if query == "" {
				c.selected = len(c.menu)
			}
		}

		c.menu = append(c.menu, choice{prefix + item.value, strings.Map(clean, item.detail)})
	}
}

func (c *chat) settings(arg string) tea.Cmd {
	name, value, sub := strings.Cut(arg, " ")
	if arg == "" {
		c.setInput(settingsPrefix)
		return nil
	}
	// Only apply explicit menu choices, never arbitrary strings from the editor.
	if !slices.ContainsFunc(c.menu, func(item choice) bool { return item.value == settingsPrefix+arg }) {
		return nil
	}

	var cmd tea.Cmd

	if !sub {
		switch name {
		case "model", "effort":
			return c.executePicker("/" + name)
		case "welcome":
			c.cfg.UI.Welcome = new(!c.cfg.welcomeEnabled())
			if *c.cfg.UI.Welcome && !c.cfg.welcomeEnabled() {
				c.add("Disabled by TOKI_WELCOME=0")
			}
		case "quota":
			c.cfg.UI.SubscriptionRefresh = new(!c.cfg.refreshLimits())
			if c.cfg.refreshLimits() {
				cmd = c.pollLimits(time.Now(), 5*time.Minute)
			} else if c.checkingLimits != nil && c.checkingLimits.row < 0 {
				c.stopLimits()
			}
		case "updates":
			c.cfg.Update.Automatic = new(!c.cfg.updatesEnabled())
			if *c.cfg.Update.Automatic && !c.cfg.updatesEnabled() {
				c.add("Disabled by TOKI_AUTO_UPDATE=0")
			}

			cmd = c.autoUpdate()
		case "mouse":
			cmd = c.toggleMouse()
		case "bash":
			c.toggleBash()
		default:
			c.setInput(settingsPrefix + name + " ")
			return nil
		}
	} else {
		switch name {
		case "budget":
			if err := c.cfg.Context.Budget.UnmarshalText([]byte(value)); err != nil {
				c.add(err.Error())
				return nil
			}

			c.cfg.configureContext(c.agent)

			if value != "off" && c.agent.Session().ContextPaused {
				c.add("Paused in this chat · /context auto to resume")
			}
		case "environment":
			c.cfg.Bash.Inherit = value
			c.agent.SetBashEnv(c.cfg.Bash)
		case "retention":
			c.cfg.Cache.Retention = value
		case "keepalive":
			enabled := value == "on"
			c.cfg.Cache.Keepalive = &enabled
		case "after":
			if value == "auto" {
				value = "0s"
			}

			c.cfg.Cache.After, _ = time.ParseDuration(value)
		}

		c.agent.SetCachePolicy(c.cfg.Cache)
		c.warned = time.Time{}
	}

	c.settingsBack(name)

	return cmd
}

func (c *chat) settingsBack(name string) {
	c.setInput(settingsPrefix)

	for i, item := range c.menu {
		if item.value == settingsPrefix+name {
			c.selected = i
			break
		}
	}
}
