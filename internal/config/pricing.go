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

package config

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/auth"
)

// Snapshot of API-equivalent rates from the Pi 1.10.0 OpenAI/Codex catalog.
// These are not subscription charges. Do not apply rates to a different gateway.
func ReferencePrices(m agent.Model) *agent.Prices {
	if !m.ChatGPT && (m.Provider != "openai-api" || m.URL != auth.OpenAI+"/responses") {
		return nil
	}

	var input, cached, output float64

	switch m.ID {
	case "gpt-6.3-astra", "gpt-6.2-astra":
		input, cached, output = 8, .4, 40
	case "gpt-6.2-sol", "gpt-6.1-sol":
		input, cached, output = 2, .1, 10
	case "gpt-6.1-terra":
		input, cached, output = 1, .05, 5
	case "gpt-6-luna":
		input, cached, output = .1, .01, .5
	case "gpt-6-astra":
		input, cached, output = 10, 1, 50
	case "gpt-6-sol":
		input, cached, output = 2, .2, 10
	case "gpt-5.6-sol":
		input, cached, output = 4, .4, 20
	case "gpt-5.6-terra":
		input, cached, output = 2, .2, 12
	case "gpt-5.6-luna":
		input, cached, output = .2, .02, 1.2
	default:
		return nil
	}

	return &agent.Prices{
		Input: input, Cached: new(cached), Output: output, Reference: true, Above: 272000,
		Long: &agent.Prices{Input: 2 * input, Cached: new(2 * cached), Output: 1.5 * output, Reference: true},
	}
}

// OpenRouter documents USD per token. Other API catalogs must declare the
// currency and unit explicitly; an unlabeled number is not a tariff.
func catalogPrices(raw json.RawMessage, openRouter bool) *agent.Prices {
	var p struct {
		Currency, Unit     string
		Prompt, Completion json.RawMessage
		Cached             json.RawMessage `json:"input_cache_read"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return nil
	}

	if p.Currency != "" && !strings.EqualFold(p.Currency, "USD") || p.Currency == "" && !openRouter {
		return nil
	}

	scale := 1.0

	switch p.Unit {
	case "per_million_tokens":
	case "per_token":
		scale = 1e6
	case "":
		if !openRouter {
			return nil
		}

		scale = 1e6
	default:
		return nil
	}

	parse := func(field json.RawMessage) (float64, bool) {
		text := string(field)
		if len(field) > 0 && field[0] == '"' {
			if json.Unmarshal(field, &text) != nil {
				return 0, false
			}
		}

		v, err := strconv.ParseFloat(text, 64)
		v *= scale

		return v, err == nil && v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
	}
	input, ok1 := parse(p.Prompt)

	output, ok2 := parse(p.Completion)
	if !ok1 || !ok2 {
		return nil
	}

	price := &agent.Prices{Input: input, Output: output}
	if cached, ok := parse(p.Cached); ok {
		price.Cached = &cached
	}

	return price
}
