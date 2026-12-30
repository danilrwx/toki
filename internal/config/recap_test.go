// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"testing"

	"github.com/danilrwx/toki/internal/agent"
)

func TestRecapRouting(t *testing.T) {
	cfg := File{Models: map[string]agent.Model{"small": {ID: "configured", Provider: "api"}}}

	active := agent.Model{ID: "gpt-6.3-astra", ChatGPT: true, Provider: "work", Responses: true}
	if _, ok := cfg.RecapModel(active); ok {
		t.Fatal("not opted in")
	}

	cfg.Recap.Enabled = true
	if _, ok := cfg.RecapModel(agent.Model{}); ok {
		t.Fatal("unexpected paid fallback")
	}

	cfg.Recap.Model = "small"

	for _, id := range []string{"gpt-6.3-astra", "gpt-6.2-sol"} {
		active.ID = id
		if m, ok := cfg.RecapModel(active); !ok || m.ID != "gpt-6-luna" || !m.ChatGPT || m.Provider != "work" || m.Prices == nil {
			t.Fatal(m.ID)
		}
	}

	if m, ok := cfg.RecapModel(agent.Model{ID: active.ID, Provider: "api"}); !ok || m.ID != "configured" {
		t.Fatal(m.ID)
	}

	cfg.Recap.AllowOtherConnection = true
	if m, ok := cfg.RecapModel(active); !ok || m.ID != "configured" || m.ChatGPT || m.Provider != "api" {
		t.Fatal("explicit recap connection ignored")
	}

	cfg.Recap.Model = ""
	if cfg.Recap.Validate() == nil {
		t.Fatal("missing explicit model")
	}
}

func TestRecapDefaults(t *testing.T) {
	active := agent.Model{ID: "current", Provider: "work", URL: "https://example.test", KeyEnv: "TEST_KEY"}

	for _, doc := range []string{"{}", "recap: {interval: 2}"} {
		cfg, err := (File{}).decode("fixture", []byte(doc))
		if err != nil {
			t.Fatal(err)
		}

		if m, ok := cfg.RecapModel(active); !ok || m.ID != active.ID || m.URL != active.URL || m.KeyEnv != active.KeyEnv || cfg.Recap.AllowOtherConnection {
			t.Fatal("default recap must stay on the active connection")
		}

		if m, ok := cfg.RecapModel(agent.Model{ID: "test", ChatGPT: true, Provider: "sub"}); !ok || m.ID != "gpt-6-luna" || m.Provider != "sub" {
			t.Fatal("subscription recap route")
		}
	}

	cfg, err := (File{}).decode("fixture", []byte("recap: {enabled: false}"))
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := cfg.RecapModel(active); ok {
		t.Fatal("explicit opt-out ignored")
	}
}
