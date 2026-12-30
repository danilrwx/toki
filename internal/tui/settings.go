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
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/terminal"
)

const settingsPrefix = "/settings "

var settingLabels = map[string]string{
	"autonomy":                "Autonomy mode",
	"recap":                   "Recaps and titles",
	"scroll_lines":            "Scroll lines",
	"image_resolution":        "Image resolution",
	"agent_max_cost_usd":      "Agent cost (USD)",
	"agent_enabled":           "Enable agents",
	"agent_background":        "Background agents",
	"agent_routes":            "Agent models",
	"agent_context":           "Agent context",
	"agent_max_parallel":      "Parallel agents",
	"agent_max_per_turn":      "Agents per turn",
	"agent_max_requests":      "Agent requests",
	"agent_max_result_tokens": "Agent result",
	"agent_max_fork_tokens":   "Agent fork",
	"agent_timeout":           "Agent timeout",

	"discovery":           "Skill discovery",
	"profile":             "Profiles",
	"appearance":          "Appearance",
	"ibis_shortcut":       "Toki game shortcut",
	"keyboard":            "Keyboard",
	"background_tasks":    "Background jobs",
	"background_on_steer": "Background on steering",
	"resume":              "Resume last viewed", "statusline": "Status line", "model": "Default model", "effort": "Reasoning effort", "mouse": "Mouse scrolling", "bash": "Show Bash commands", "retention": "Cache retention", "keepalive": "Cache keepalive", "after": "Keepalive delay", "environment": "Bash environment",
	"code_background": "Code background", "prompt_background": "Prompt background", "input_background": "Input background", "transparent_background": "Transparent background", "welcome": "Welcome screen", "updates": "Automatic updates", "quota": "Subscription refresh", "budget": "Context budget", "action": "When context fills", "extended": "Extended context",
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

func (c *chat) configuredEffort() string {
	alias := c.agent.Session().Alias
	return cmp.Or(c.cfg.ModelEffort(alias, c.cfg.Models[alias]), "default")
}

// Keep settings in the normal command picker, including its search and scroll.
func (c *chat) settingsMenu(query string) {
	cache := c.cfg.Cache
	retention := cmp.Or(cache.Retention, "auto")
	inherit := cmp.Or(c.cfg.Bash.Inherit, "all")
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

	autonomy := c.cfg.AutonomyMode()
	budget := c.cfg.Context.Budget.String()
	d := c.cfg.Agents
	items := []choice{
		{"model", cmp.Or(c.cfg.Default, "not set")},
		{"effort", c.configuredEffort()},
		{"mouse", onOff(c.view.MouseWheelEnabled)},
		{"scroll_lines", strconv.Itoa(c.view.MouseWheelDelta)},
		{"bash", onOff(c.expanded)},
		{"welcome", onOff(c.cfg.WelcomeEnabled())},
		{"ibis_shortcut", onOff(c.cfg.IbisShortcutEnabled())},
		{"keyboard", "→"},
		{"code_background", onOff(c.cfg.UI.CodeBackground)},
		{"prompt_background", onOff(c.cfg.UI.PromptBackground)},
		{"input_background", onOff(c.cfg.UI.InputBackground)},
		{"transparent_background", onOff(c.cfg.UI.TransparentBackground)},
		{"statusline", "→"},
		{"appearance", "→"},
		{"profile", c.cfg.UI.ProfileName()},
		{"retention", retention},
		{"keepalive", keepLabel},
		{"after", delayLabel},
		{"budget", budget},
		{"action", c.cfg.Context.FillAction()},
		{"extended", onOff(c.cfg.Context.AllowsExtended())},
		{"image_resolution", cmp.Or(c.cfg.Context.ImageResolution, "auto")},
		{"autonomy", autonomy},
		{"recap", onOff(c.cfg.Recap.Enabled)},
		{"resume", onOff(c.cfg.UI.ResumeLastViewed)},
		{"discovery", cmp.Or(c.cfg.Skills.Discovery, "compact")},
		{"environment", inherit},
		{"background_tasks", onOff(c.cfg.BackgroundTasksEnabled())},
		{"background_on_steer", onOff(c.cfg.UI.BackgroundOnSteer)},
		{"quota", onOff(c.cfg.RefreshLimits())},
		{"updates", onOff(c.cfg.UpdatesEnabled())},
		{"agent_enabled", onOff(d.Enabled)},
		{"agent_background", onOff(d.Background)},
		{"agent_routes", "Ctrl+A"},
		{"agent_context", d.Context},
		{"agent_max_parallel", strconv.Itoa(d.Parallel)},
		{"agent_max_per_turn", strconv.Itoa(d.PerTurn)},
		{"agent_max_requests", strconv.Itoa(d.Requests)},
		{"agent_max_result_tokens", strconv.Itoa(d.ResultTokens)},
		{"agent_max_fork_tokens", strconv.Itoa(d.ForkTokens)},
		{"agent_timeout", settingDuration(d.Timeout)},
		{"agent_max_cost_usd", strconv.FormatFloat(d.MaxCost, 'f', -1, 64)},
	}
	name, q, sub := strings.Cut(query, " ")
	current := ""

	prefix := settingsPrefix
	if sub {
		prefix += name + " "
		query = q

		switch name {
		case "scroll_lines":
			current = strconv.Itoa(c.view.MouseWheelDelta)

			items = nil
			for n := 1; n <= config.MaxScrollLines; n++ {
				items = append(items, choice{strconv.Itoa(n), ""})
			}
		case "keyboard":
			c.keyboardMenu(q)
			return
		case "agent_context", "agent_max_parallel", "agent_max_per_turn", "agent_max_requests", "agent_max_result_tokens", "agent_max_fork_tokens", "agent_timeout", "agent_max_cost_usd":
			for _, item := range items {
				if item.value == name {
					current = item.detail
					break
				}
			}

			items = nil
			for _, v := range strings.Fields(agentOptions[name]) {
				items = append(items, choice{v, ""})
			}
		case "agent_routes":
			current = "Ctrl+A"
			items = nil
		case "model", "effort":
			c.commandChoices("/"+name, q, prefix)
			return
		case "recap":
			current = onOff(c.cfg.Recap.Enabled)
			items = []choice{{"on", "Refresh the recap and title · may cost money"}, {"off", "Disable manual and background recaps"}}
		case "autonomy":
			current = autonomy
			items = []choice{{"normal", "Stop at the final answer"}, {"persistent", "Review work against your goal and continue if needed"}}
		case "image_resolution":
			current = cmp.Or(c.cfg.Context.ImageResolution, "auto")
			items = []choice{{"auto", "Fit screenshots within 1920×1080 or 1080×1920"}, {"original", "Full resolution for small text and fine detail"}}
		case "extended":
			current = onOff(c.cfg.Context.AllowsExtended())
			items = []choice{{"on", "Allow higher input tiers"}, {"off", "Guard the standard tier · supported OpenAI models"}}
		case "action":
			current = c.cfg.Context.FillAction()
			items = []choice{{"archive", "Local only · no model request"}, {"compact", "Summarize with the model · uses quota"}, {"hybrid", "Archive first, then summarize if needed · uses quota"}}
		case "budget":
			current = budget

			items = []choice{{"auto", "Follow the model context window"}, {"off", "Manual /archive or /compact only"}}
			for _, n := range []int{32000, 64000, 128000, 256000, 512000} {
				items = append(items, choice{strconv.Itoa(n), "tokens · may invalidate cached input"})
			}
		case "retention":
			current = retention
			items = []choice{{"auto", "Provider default"}, {"in-memory", "Request in-memory caching"}, {"24h", "Request extended retention"}}
		case "keepalive":
			current = keep
			items = []choice{{"off", "No background cache refreshes"}, {"on", "Smart · may use quota or incur charges"}}
		case "after":
			current = delay

			items = []choice{{"auto", autoDelay + " idle · based on retention"}}
			for _, d := range []string{"4m", "10m", "30m", "1h", "23h"} {
				items = append(items, choice{d, "Delay between refresh attempts"})
			}
		case "discovery":
			current = cmp.Or(c.cfg.Skills.Discovery, "compact")
			items = []choice{{"compact", "Names and short descriptions"}, {"names", "Names only"}, {"full", "Paths and descriptions"}}
		case "environment":
			current = inherit
			items = []choice{{"minimal", "Standard variables + allow"}, {"none", "Only allowlisted variables"}, {"all", "All except model keys and denied variables"}}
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

		c.menu = append(c.menu, choice{prefix + item.value, strings.Map(terminal.Clean, item.detail)})
	}

	if !sub {
		c.groupBy(query != "", func(value string) string { return settingInfo[strings.TrimPrefix(value, settingsPrefix)].group })
	}
}

func (c *chat) settingNotice(text string) {
	c.panelNotice = singleLine(text)
	c.add(text)
}

func (c *chat) settings(arg string) tea.Cmd {
	c.panelNotice = ""

	name, value, sub := strings.Cut(arg, " ")
	if arg == "" {
		c.setInput(settingsPrefix)
		return nil
	}
	// Only apply explicit menu choices, never arbitrary strings from the editor.
	if !slices.ContainsFunc(c.menu, func(item choice) bool { return item.value == settingsPrefix+arg }) {
		return nil
	}

	if name == "keyboard" && sub {
		c.keyboardSetting(value)
		return nil
	}

	if name == "agent_routes" {
		c.setInput("/model ")
		return nil
	}

	if strings.HasPrefix(name, "agent_") && (sub || name == "agent_enabled" || name == "agent_background") {
		c.agentSetting(name, value)
		return nil
	}

	save := func(section, key string, v any) bool {
		if err := c.cfg.SaveSetting(section, key, v); err != nil {
			c.settingNotice("! Settings not saved: " + err.Error())
			return false
		}

		return true
	}

	var cmd tea.Cmd

	if !sub {
		switch name {
		case "resume":
			if !save("ui", "resume_last_viewed", !c.cfg.UI.ResumeLastViewed) {
				return nil
			}

			c.cfg.UI.ResumeLastViewed = !c.cfg.UI.ResumeLastViewed
		case "profile":
			c.restoreDraft()
			return c.profileCommand("/profile", "")
		case "appearance":
			c.restoreDraft()
			c.openAppearance()

			return nil
		case "statusline":
			c.restoreDraft()
			return c.openStatuslineEditor()
		case "code_background", "prompt_background", "input_background", "transparent_background":
			enabled := &c.cfg.UI.CodeBackground

			switch name {
			case "transparent_background":
				enabled = &c.cfg.UI.TransparentBackground
			case "input_background":
				enabled = &c.cfg.UI.InputBackground
			case "prompt_background":
				enabled = &c.cfg.UI.PromptBackground
			}

			if !save("ui", name, !*enabled) {
				return nil
			}

			*enabled = !*enabled

			c.syncBackgrounds()
		case "background_on_steer":
			on := !c.cfg.UI.BackgroundOnSteer
			if save("ui", name, on) {
				c.cfg.UI.BackgroundOnSteer = on
			}
		case "background_tasks":
			if c.cancel != nil {
				c.settingNotice("Wait for the active turn to finish")
				return nil
			}

			on := !c.cfg.BackgroundTasksEnabled()
			if !save("ui", "background_tasks", on) {
				return nil
			}

			c.cfg.UI.BackgroundTasks = &on
			c.resetTasks(c.agent)

		case "ibis_shortcut":
			on := !c.cfg.IbisShortcutEnabled()
			if !save("ui", "ibis_shortcut", on) {
				return nil
			}

			c.cfg.UI.IbisShortcut = &on
		case "welcome":
			if !save("ui", "welcome", !c.cfg.WelcomeEnabled()) {
				return nil
			}

			c.cfg.UI.Welcome = new(!c.cfg.WelcomeEnabled())
			if *c.cfg.UI.Welcome && !c.cfg.WelcomeEnabled() {
				c.settingNotice("Disabled by TOKI_WELCOME=0")
			}
		case "quota":
			if !save("ui", "subscription_refresh", !c.cfg.RefreshLimits()) {
				return nil
			}

			c.cfg.UI.SubscriptionRefresh = new(!c.cfg.RefreshLimits())
			if c.cfg.RefreshLimits() {
				cmd = c.pollLimits(time.Now(), 5*time.Minute)
			} else if c.checkingLimits != nil && c.checkingLimits.card == nil {
				c.stopLimits()
			}
		case "updates":
			if !save("update", "automatic", !c.cfg.UpdatesEnabled()) {
				return nil
			}

			c.cfg.Update.Automatic = new(!c.cfg.UpdatesEnabled())
			if *c.cfg.Update.Automatic && !c.cfg.UpdatesEnabled() {
				c.settingNotice("Disabled by TOKI_AUTO_UPDATE=0")
			}

			cmd = c.autoUpdate()
		case "mouse":
			if !save("ui", "mouse", !c.view.MouseWheelEnabled) {
				return nil
			}

			cmd = c.toggleMouse()
			c.cfg.UI.Mouse = new(c.view.MouseWheelEnabled)
		case "bash":
			next := c.cfg
			next.UI.ShowBash = !c.expanded

			next.UI.Appearance.DetailedTools = false
			if err := next.SaveAppearance(c.cfg); err != nil {
				c.settingNotice("! Bash: " + err.Error())
				return nil
			}

			c.cfg.UI = next.UI
			c.expanded = next.UI.ShowBash
			c.toolDetails = false
			c.appearance.DetailedTools = false
			c.reflow()
		default:
			c.setInput(settingsPrefix + name + " ")
			return nil
		}
	} else if name == "model" {
		if err := c.cfg.SaveDefaultModel(value); err != nil {
			c.settingNotice("! Default model: " + err.Error())
			return nil
		}

		c.settingNotice("Default model · " + value)
	} else if name == "effort" {
		alias := c.agent.Session().Alias

		if value == "default" {
			value = ""
		}

		if !save("effort", alias, value) {
			return nil
		}

		if c.cfg.Effort == nil {
			c.cfg.Effort = make(map[string]string)
		}

		c.cfg.Effort[alias] = value
		if err := c.agent.SetDefaultEffort(value); err != nil {
			c.settingNotice("! Default saved, but chat unchanged: " + err.Error())
		}
	} else {
		switch name {
		case "recap":
			enabled := value == "on"
			if !save("recap", "enabled", enabled) {
				return nil
			}

			c.cfg.Recap.Enabled = enabled
			if !enabled {
				c.endRecap()
			}
		case "autonomy":
			if c.cancel != nil {
				c.settingNotice("Wait for the active turn to finish")
				return nil
			}

			if !save("autonomy", "mode", value) {
				return nil
			}

			c.cfg.Autonomy.Mode = value
			c.agent.SetAutonomy(c.cfg.Autonomy)
		case "scroll_lines":
			lines, _ := strconv.Atoi(value)
			if !save("ui", name, lines) {
				return nil
			}

			c.cfg.UI.ScrollLines = lines
			c.view.MouseWheelDelta = lines
		case "image_resolution":
			if !save("context", name, value) {
				return nil
			}

			c.cfg.Context.ImageResolution = value
			c.applyContextPolicy()
		case "extended":
			if !save("context", "extended", value == "on") {
				return nil
			}

			c.cfg.Context.Extended = new(value == "on")
			c.applyContextPolicy()
		case "action":
			if !save("context", "action", value) {
				return nil
			}

			c.cfg.Context.Action = value
			c.applyContextPolicy()

			if c.cfg.Context.Budget.String() == "off" {
				c.settingNotice("Automatic context management is off · /settings budget")
			} else if c.agent.Session().ContextPaused {
				c.settingNotice("Paused in this chat · /context auto to resume")
			}
		case "budget":
			if !save("context", "budget", value) {
				return nil
			}

			if err := c.cfg.Context.Budget.UnmarshalText([]byte(value)); err != nil {
				c.settingNotice(err.Error())
				return nil
			}

			c.applyContextPolicy()

			if value != "off" && c.agent.Session().ContextPaused {
				c.settingNotice("Paused in this chat · /context auto to resume")
			}
		case "discovery":
			if !save("skills", "discovery", value) {
				return nil
			}

			c.cfg.Skills.Discovery = value
			c.workspace.SetDiscovery(value)
		case "environment":
			if !save("bash", "inherit", value) {
				return nil
			}

			c.cfg.Bash.Inherit = value
			c.agent.SetBashEnv(c.cfg.Bash)
		case "retention":
			if !save("cache", "retention", value) {
				return nil
			}

			c.cfg.Cache.Retention = value
		case "keepalive":
			if !save("cache", "keepalive", value == "on") {
				return nil
			}

			enabled := value == "on"
			c.cfg.Cache.Keepalive = &enabled
		case "after":
			if value == "auto" {
				value = "0s"
			}

			if !save("cache", "after", value) {
				return nil
			}

			c.cfg.Cache.After, _ = time.ParseDuration(value)
		}

		c.agent.SetCachePolicy(c.cfg.Cache)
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
