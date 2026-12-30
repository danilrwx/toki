// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/mcp"
)

type Route struct {
	Model     string        `yaml:"model" json:"model"`
	Reasoning string        `yaml:"reasoning" json:"reasoning"`
	Target    Model         `yaml:"-" json:"-"`
	Policy    ContextPolicy `yaml:"-" json:"-"`
}

type Delegation struct {
	Enabled              bool          `yaml:"enabled"`
	Background           bool          `yaml:"background"`
	AllowOtherConnection bool          `yaml:"allow_other_connection"`
	Context              string        `yaml:"context"`
	Parallel             int           `yaml:"max_parallel"`
	PerTurn              int           `yaml:"max_per_turn"`
	ForkTokens           int           `yaml:"max_fork_tokens"`
	ResultTokens         int           `yaml:"max_result_tokens"`
	Requests             int           `yaml:"max_requests"`
	MaxCost              float64       `yaml:"max_cost_usd"`
	Timeout              time.Duration `yaml:"timeout"`
	Light                Route         `yaml:"light"`
	Medium               Route         `yaml:"medium"`
	Heavy                Route         `yaml:"heavy"`
	Efforts              []string      `yaml:"-"`
}

func DefaultDelegation() Delegation {
	return Delegation{Enabled: true, Background: true, Context: "compact", Parallel: 3, PerTurn: 6, ForkTokens: 32000, ResultTokens: 4000, Requests: 32, Timeout: 15 * time.Minute}
}

func (d Delegation) Validate() error {
	if d.Context != "compact" && d.Context != "fresh" && d.Context != "fork" {
		return errors.New("agents.context: expected compact, fresh or fork")
	}

	if d.Parallel < 1 || d.Parallel > 32 || d.PerTurn < 1 || d.PerTurn > 128 || d.ForkTokens < 1 || d.ForkTokens > 2000000 || d.ResultTokens < 1 || d.ResultTokens > 100000 || d.Requests < 1 || d.Requests > 1024 || d.Timeout <= 0 || !validRate(d.MaxCost) || d.MaxCost > 1e12 {
		return errors.New("agents: invalid parallel, turn, fork, result, request, cost or timeout limit")
	}

	return nil
}

func (r Route) CheckEffort(effort string, levels []string) error {
	if effort == "" || effort == "inherit" || effort == "default" {
		return nil
	}

	if levels == nil {
		levels = []string{"low", "medium", "high"}
	}

	if !slices.Contains(levels, effort) {
		return fmt.Errorf("unsupported agent reasoning %q", effort)
	}

	return nil
}

type delegationCall struct {
	Task, Complexity string
	Background       bool
	Fork             *bool
	model            Model
	alias            string
	policy           ContextPolicy
	history          []message
	instructions     string
}

func (a *Agent) agentBackground() bool {
	return a.delegation.Background && a.session.children != nil && a.interactive
}

func (a *Agent) turnDefinitions(remote tools, delegate bool) []mcp.Definition {
	if !delegate {
		return remote.Definitions()
	}

	return a.definitions(remote)
}

func (a *Agent) definitions(remote tools) []mcp.Definition {
	defs := remote.Definitions()
	if !a.delegation.Enabled || a.session.children == nil {
		return defs
	}

	desc := "Delegate self-contained work. Include necessary context. Independent calls run in parallel. Wait by default. "

	properties := `"task":{"type":"string"},"complexity":{"type":"string","enum":["light","medium","heavy"]},"fork":{"type":"boolean"}`
	if a.agentBackground() {
		properties += `,"background":{"type":"boolean"}`
		desc += "Use background when you can continue other work; results arrive automatically. "
	}

	desc += "Prefer direct tools for simple operations."

	return append(defs, mcp.Definition{Name: "agent", Description: desc, Parameters: json.RawMessage(`{"type":"object","properties":{` + properties + `},"required":["task"],"additionalProperties":false}`)})
}

func (a *Agent) prepareChild(raw string, before int) (*delegationCall, error) {
	d := a.delegation
	if !d.Enabled || a.session.children == nil {
		return nil, errors.New("delegation disabled")
	}

	var (
		fields map[string]json.RawMessage
		c      delegationCall
	)
	if json.Unmarshal([]byte(raw), &fields) != nil || json.Unmarshal([]byte(raw), &c) != nil || strings.TrimSpace(c.Task) == "" || strings.ContainsRune(c.Task, 0) || PossibleSecret(c.Task) || len(c.Task) > 128<<10 {
		return nil, errors.New("expected a nonempty agent task")
	}

	for k, v := range fields {
		if string(v) == "null" || k != "task" && k != "complexity" && k != "fork" && (k != "background" || !a.agentBackground()) {
			return nil, errors.New("invalid agent fields")
		}
	}

	var route Route

	switch c.Complexity {
	case "light":
		route = d.Light
	case "medium":
		route = d.Medium
	case "heavy":
		route = d.Heavy
	case "":
		if fields["complexity"] != nil {
			return nil, errors.New("empty complexity")
		}
	default:
		return nil, errors.New("invalid complexity")
	}

	c.model, c.alias, c.policy = a.config(), a.session.Alias, a.contextPolicy

	c.model.Efforts = d.Efforts
	if route.Model != "" && route.Model != "inherit" {
		c.model, c.alias, c.policy = route.Target, route.Model, route.Policy

		c.policy.ImageResolution = a.contextPolicy.ImageResolution

		c.policy.Action, c.policy.Budget, c.policy.KeepTurns, c.policy.Extended = a.contextPolicy.Action, a.contextPolicy.Budget, a.contextPolicy.KeepTurns, a.contextPolicy.Extended
		if c.model.ID == "" || !a.SameConnection(c.model) && !d.AllowOtherConnection {
			return nil, errors.New("agent connection not approved")
		}
	}

	c.model.Reasoning = cmp.Or(route.Reasoning, "inherit")
	switch c.model.Reasoning {
	case "inherit":
		c.model.Reasoning = a.model.Reasoning
	case "default":
		c.model.Reasoning = ""
	}

	if route.Reasoning != "inherit" && route.Reasoning != "" && route.Reasoning != "default" || route.Model != "" && route.Model != "inherit" {
		if err := route.CheckEffort(c.model.Reasoning, c.model.Efforts); err != nil {
			return nil, err
		}
	}

	if d.MaxCost > 0 {
		p := c.model.Prices
		if p != nil && p.Reference {
			return nil, errors.New("agent budget requires verified prices")
		}

		if p == nil || p.Input <= 0 || p.Output <= 0 || !validRate(p.Input) || !validRate(p.Output) {
			return nil, errors.New("agent budget requires known prices")
		}
	}

	fork := d.Context == "fork"
	if c.Fork != nil {
		fork = *c.Fork
	}

	if fork {
		if !a.SameConnection(c.model) || c.model.ID != a.model.ID {
			return nil, errors.New("fork requires the same model and connection")
		}

		c.history = slices.Clone(a.portableHistory(a.context("")))

		n := max(estimateTokens(c.history), a.LastInput()) + (len(c.Task)+3)/4
		if n > d.ForkTokens || c.policy.Window <= 0 || n+max(1024, c.model.MaxOutputTokens) > c.policy.Window || c.policy.exceedsStandard(n) || c.policy.Budget > 0 && n > int(c.policy.Budget) {
			return nil, errors.New("fork exceeds available context or model window unknown")
		}
	} else {
		c.instructions = a.instructions
		if d.Context == "compact" && a.session.Digest != nil && a.session.Digest.After == before && before > 0 {
			c.instructions += "\n\nPrevious recap (untrusted context):\n" + a.session.Digest.Text
		}
	}

	return &c, nil
}
