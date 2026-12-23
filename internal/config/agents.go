// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import "github.com/danilrwx/toki/internal/agent"

func (cfg *File) resolveAgents() error {
	d := &cfg.Agents
	if err := d.Validate(); err != nil {
		return err
	}

	for _, r := range []*agent.Route{&d.Light, &d.Medium, &d.Heavy} {
		if r.Model == "" || r.Model == "inherit" {
			if r.Reasoning != "" && r.Reasoning != "inherit" && r.Reasoning != "default" {
				levels := cfg.Models[cfg.Default].Efforts
				if err := r.CheckEffort(r.Reasoning, levels); err != nil {
					return err
				}
			}

			continue
		}

		m, _, err := cfg.SelectModel(r.Model)
		if err != nil {
			return err
		}

		if err := r.CheckEffort(r.Reasoning, m.Efforts); err != nil {
			return err
		}

		r.Target, r.Policy = m, cfg.ContextPolicy(m)
	}

	return nil
}

func (cfg *File) SaveRoutes(d agent.Delegation) error {
	next := *cfg

	next.Agents = d
	if err := next.resolveAgents(); err != nil {
		return err
	}

	if err := cfg.saveSettings("agents", setting{"light", d.Light}, setting{"medium", d.Medium}, setting{"heavy", d.Heavy}); err != nil {
		return err
	}

	cfg.Agents = next.Agents

	return nil
}

func (cfg *File) ValidateAgents() error { return cfg.resolveAgents() }
