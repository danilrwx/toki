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
	"errors"
	"strconv"
)

// Zero value is automatic. Explicit YAML 0 keeps the old disabled behavior.
type Budget int

const (
	AutoBudget     Budget = 0
	DisabledBudget Budget = -1
)

func (b *Budget) UnmarshalText(text []byte) error {
	switch string(text) {
	case "auto":
		*b = AutoBudget
	case "0", "off":
		*b = DisabledBudget
	default:
		n, err := strconv.Atoi(string(text))
		if err != nil || n <= 0 {
			return errors.New("context.budget: expected auto, off or a positive token count")
		}

		*b = Budget(n)
	}

	return nil
}

func (b Budget) String() string {
	switch b {
	case AutoBudget:
		return "auto"
	case DisabledBudget:
		return "off"
	default:
		return strconv.Itoa(int(b))
	}
}

type ContextPolicy struct {
	ImageResolution string `yaml:"image_resolution"`
	Action          string `yaml:"action"`
	Extended        *bool  `yaml:"extended"`
	StandardLimit   int    `yaml:"-"`
	Budget          Budget `yaml:"budget"`
	KeepTurns       int    `yaml:"keep_turns"`
	Window          int    `yaml:"-"`
}

func (p ContextPolicy) AllowsExtended() bool { return p.Extended != nil && *p.Extended }

// A safety margin covers message framing, tools and uncertainty in the tail.
// This is an estimate, not a server-enforced token ceiling.
func (p ContextPolicy) exceedsStandard(input int) bool {
	return !p.AllowsExtended() && p.StandardLimit > 0 && input > p.StandardLimit-p.StandardLimit/20
}

func (p ContextPolicy) FillAction() string {
	if p.Action == "" {
		return "compact"
	}

	return p.Action
}

func (p ContextPolicy) Validate() error {
	if p.ImageResolution != "" && p.ImageResolution != "auto" && p.ImageResolution != "original" {
		return errors.New("context.image_resolution: expected auto or original")
	}

	switch p.FillAction() {
	case "archive", "compact", "hybrid":
	default:
		return errors.New("context.action: expected archive, compact or hybrid")
	}

	if p.Budget < DisabledBudget || p.KeepTurns < 0 {
		return errors.New("invalid context budget or negative keep_turns")
	}

	return nil
}
func (a *Agent) SetContextPolicy(p ContextPolicy) { a.contextPolicy = p }

type pressure int

const (
	skip pressure = iota
	economic
	force
	emergency
)

func (p ContextPolicy) pressure(used int) pressure {
	if p.Budget == DisabledBudget {
		return skip
	}

	if p.Window > 0 && float64(used) >= 0.95*float64(p.Window) {
		return emergency
	}

	if p.Budget > 0 {
		budget := int(p.Budget)
		if used >= budget {
			return force
		}

		if used >= budget-budget/5 {
			return economic
		}

		return skip
	}

	if p.Window <= 0 {
		return skip
	}

	fraction := float64(used) / float64(p.Window)
	switch {
	case fraction >= 0.85:
		return force
	case fraction >= 0.70:
		return economic
	default:
		return skip
	}
}
