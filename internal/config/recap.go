// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import "github.com/danilrwx/toki/internal/agent"

func (cfg *File) SaveRecapModel(name string) error {
	if _, _, err := cfg.SelectModel(name); err != nil {
		return err
	}

	if err := cfg.saveSettings("recap", setting{"model", name}, setting{"enabled", true}, setting{"allow_other_connection", true}); err != nil {
		return err
	}

	cfg.Recap.Model = name
	cfg.Recap.Enabled = true
	cfg.Recap.AllowOtherConnection = true

	return nil
}

// Keep subscriptions on the active account unless the user explicitly opts out.
func (cfg File) RecapModel(active agent.Model) (agent.Model, bool) {
	if !cfg.Recap.Enabled {
		return agent.Model{}, false
	}

	if active.ChatGPT && !cfg.Recap.AllowOtherConnection {
		active.ID = "gpt-6-luna"
		active.Reasoning = "low"
		active.Prices = ReferencePrices(active)

		return active, true
	}

	if cfg.Recap.Model == "" {
		return active, active.ID != ""
	}

	m, _, err := cfg.SelectModel(cfg.Recap.Model)

	return m, err == nil
}
