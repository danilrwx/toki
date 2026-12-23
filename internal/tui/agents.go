// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

type childWake struct{ owner *agent.Children }

func (c *chat) listenChildren() tea.Cmd {
	pool := c.agent.Children()
	if pool == nil || pool == c.childListening || c.taskReady || !c.cfg.Agents.Enabled {
		return nil
	}

	c.childListening = pool
	ctx := c.ctx

	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case <-pool.Wake():
			return childWake{pool}
		}
	}
}

func (c *chat) taskList(agents bool) []agent.TaskInfo {
	if !agents {
		if c.tasks != nil {
			return c.tasks.List()
		}

		return nil
	}

	var list []agent.TaskInfo

	if pool := c.agent.Children(); pool != nil {
		for _, j := range pool.List() {
			list = append(list, agent.TaskInfo{ID: -j.ID, Command: j.Task, Started: j.Started, Ended: j.Ended, Stopped: j.Stopped, Failed: j.Failed})
		}
	}

	return list
}

func (c *chat) childTranscript(id, width, height int) *transcript {
	if pool := c.agent.Children(); pool != nil {
		for _, job := range pool.List() {
			if job.ID == id {
				return c.childHistory(job, pool.Transcript(id), width, height)
			}
		}
	}

	return c.childHistory(agent.ChildInfo{}, nil, width, height)
}

func (c *chat) childHistory(job agent.ChildInfo, entries []agent.Entry, width, height int) *transcript {
	t := transcript{
		appearance: c.appearance, palette: c.palette, codeBackground: c.codeBackground,
		promptBackground: c.promptBackground, noColor: c.noColor,
		view: viewport.New(width, height),
	}
	if p := c.taskPanel; p != nil {
		t.expanded, t.toolDetails = p.tools > 0, p.tools == 2
	}

	if (len(entries) == 0 || entries[0].Kind != agent.UserEntry) && job.Task != "" {
		entries = append([]agent.Entry{{Kind: agent.UserEntry, Text: job.Task}}, entries...)
	}

	failed := false

	for _, e := range entries {
		e.Text = ansi.Strip(e.Text)
		if agent.PossibleSecret(e.Text) {
			e.Text = "[Possible secret hidden]"
		}

		failed = failed || e.Kind == agent.FailureEntry
		t.appendHistoryEntry(e)
	}

	if job.Interrupted {
		t.thread = append(t.thread, entry{prefix: "!", text: "Interrupted · verify effects before retrying"})
	} else if job.Failed && !failed && job.Result != "" {
		text := strings.Join(taskTextLines(job.Result, width, "Failed"), "\n")
		t.thread = append(t.thread, entry{prefix: "!", text: text})
	}

	if len(t.thread) == 0 {
		t.thread = append(t.thread, entry{prefix: "·", text: "No transcript yet"})
	}

	t.reflow()

	return &t
}

type routeEditor struct {
	alias    string
	selected int
	draft    agent.Delegation
}

func routes(d *agent.Delegation) []*agent.Route { return []*agent.Route{&d.Light, &d.Medium, &d.Heavy} }

func (c *chat) routeKey(key string) {
	p := c.routes
	r := routes(&p.draft)[p.selected]

	switch key {
	case "esc", "ctrl+c":
		c.routes = nil
	case "up":
		p.selected = (p.selected + 2) % 3
	case "down":
		p.selected = (p.selected + 1) % 3
	case " ", "space":
		if r.Model == p.alias {
			*r = agent.Route{}
		} else {
			*r = agent.Route{Model: p.alias, Reasoning: "inherit"}
		}
	case "left", "right":
		if r.Model != p.alias {
			return
		}

		levels := append([]string{"inherit"}, effortLevels(c.cfg.Models[p.alias])...)

		i := max(0, slices.Index(levels, cmp.Or(r.Reasoning, "inherit")))

		step := 1
		if key == "left" {
			step = -1
		}

		r.Reasoning = levels[(i+step+len(levels))%len(levels)]
	case "ctrl+s":
		if err := c.cfg.SaveRoutes(p.draft); err != nil {
			c.panelNotice = singleLine(err.Error())
			return
		}

		c.applyDelegation()
		c.routes = nil
	}
}

func (c *chat) applyDelegation() {
	c.agent.SetDelegation(c.cfg.AgentSettings(c.agent.Session().Alias).Agents)
}

func (c *chat) routeView() string {
	p := c.routes

	var rows []string

	for i, r := range routes(&p.draft) {
		mark := "○"
		if r.Model == p.alias {
			mark = "●"
		}

		label := fmt.Sprintf("%s %-7s %s · %s", mark, []string{"Light", "Medium", "Heavy"}[i], cmp.Or(r.Model, "inherit"), cmp.Or(r.Reasoning, "inherit"))
		rows = append(rows, panelSelection(singleLine(label), i == p.selected))
	}

	if !c.agent.SameConnection(c.cfg.Models[p.alias]) && !c.cfg.Agents.AllowOtherConnection {
		rows = append(rows, "Other connections blocked · agents.allow_other_connection")
	}

	if c.panelNotice != "" {
		rows = append(rows, c.panelNotice)
	}

	return panelScreen("Agents · "+singleLine(p.alias), rows, "Space Assign · ←→ Reasoning · Ctrl+S Save · Esc Cancel", c.width, c.height)
}

func (c *transcript) recordAgent(id int, task, args string) {
	c.thread = append(c.thread, entry{mcp: true, childID: id, arguments: safeToolArguments(args), text: singleLine(strings.Map(terminal.Clean, task)), calls: []string{"agent"}})
	if agent.PossibleSecret(task) {
		c.thread[len(c.thread)-1].text = "[hidden]"
	}
}

func agentSummary(item *entry) string {
	if len(item.finished) == 0 {
		return item.text
	}

	done := item.finished[0]
	if done.Background && done.ChildUsage.Requests == 0 {
		return fmt.Sprintf("a%d · %s · background", done.ChildID, singleLine(done.Model))
	}

	return fmt.Sprintf("a%d · %s · %s · %d requests%s", done.ChildID, singleLine(done.Model), cmp.Or(done.Complexity, "inherit"), done.ChildUsage.Requests, tokenStats(done.ChildUsage))
}

func childUsage(u agent.Usage) string {
	cost := terminal.UsageCell(u, "Est. cost")
	if u.ReferenceCost && u.CostKnown {
		cost += " API equiv."
	}

	return fmt.Sprintf("%s · %s total · %s without reads · %s requests", cost, terminal.UsageCell(u, "Total"), terminal.UsageCell(u, "Without reads"), terminal.UsageCell(u, "Requests"))
}

var agentOptions = map[string]string{
	"agent_context":           "compact fresh fork",
	"agent_max_parallel":      "1 2 3 4 6 8",
	"agent_max_per_turn":      "1 2 3 4 6 8 12 16",
	"agent_max_requests":      "4 8 16 32 64 128",
	"agent_max_result_tokens": "1000 2000 4000 8000 16000",
	"agent_max_fork_tokens":   "8000 16000 32000 64000 128000",
	"agent_timeout":           "1m 5m 10m 15m 30m 1h",
	"agent_max_cost_usd":      "0 0.1 0.5 1 2 5 10",
}

func (c *chat) agentSetting(name, value string) {
	if c.cancel != nil {
		c.settingNotice("Wait for the active turn to finish")
		return
	}

	d := c.cfg.Agents
	if d.Parallel == 0 {
		d = agent.DefaultDelegation()
	}

	key := strings.TrimPrefix(name, "agent_")

	var save any = value

	n, _ := strconv.Atoi(value)

	switch key {
	case "enabled":
		d.Enabled = !d.Enabled
		save = d.Enabled
	case "background":
		d.Background = !d.Background
		save = d.Background
	case "context":
		d.Context = value
	case "max_parallel":
		d.Parallel = n
		save = n
	case "max_per_turn":
		d.PerTurn = n
		save = n
	case "max_requests":
		d.Requests = n
		save = n
	case "max_result_tokens":
		d.ResultTokens = n
		save = n
	case "max_fork_tokens":
		d.ForkTokens = n
		save = n
	case "max_cost_usd":
		d.MaxCost, _ = strconv.ParseFloat(value, 64)
		save = d.MaxCost
	case "timeout":
		d.Timeout, _ = time.ParseDuration(value)
	default:
		return
	}

	next := c.cfg

	next.Agents = d
	if err := next.ValidateAgents(); err != nil {
		c.settingNotice("! " + err.Error())
		return
	}

	if err := c.cfg.SaveSetting("agents", key, save); err != nil {
		c.settingNotice("! Settings not saved: " + err.Error())
		return
	}

	c.cfg.Agents = d
	c.applyDelegation()
	c.settingsBack(name)
}

func (c *chat) refreshChildren() {
	pool := c.agent.Children()
	if pool == nil {
		return
	}

	jobs := pool.List()
	if len(jobs) == 0 {
		return
	}

	for i := range c.thread {
		item := &c.thread[i]
		if item.childID == 0 || len(item.finished) == 0 || !item.finished[0].Background {
			continue
		}

		for _, j := range jobs {
			if j.ID == item.childID && !j.Ended.IsZero() {
				item.finished[0].ChildUsage = j.Usage
				item.tools.failed = j.Failed
				item.tools.elapsed = j.Ended.Sub(j.Started)

				break
			}
		}
	}

	c.reflow()
}
