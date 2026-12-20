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
	"crypto/sha256"
	"encoding/json"
	"slices"
)

// Retain only digests of the previous wire prefix, never request bodies.
type prefixState struct {
	names                                    []string
	model, tools, instructions, key, history [32]byte
	size                                     int
}

func digest(v any) [32]byte { data, _ := json.Marshal(v); return sha256.Sum256(data) }

type PrefixReport struct {
	Known, First, Model, Tools, Instructions, Key, AppendOnly bool
	Added, Removed                                            []string `json:",omitempty"`
}

// Only names of advertised functions enter diagnostics, not their schemas or arguments.
func toolNames(defs any) []string {
	items, _ := defs.([]any)

	var names []string

	for _, item := range items {
		if _, ok := item.(json.RawMessage); ok {
			names = append(names, "bash")
			continue
		}

		fn, _ := item.(map[string]any)
		if nested, ok := fn["function"].(map[string]any); ok {
			fn = nested
		}

		if name, ok := fn["name"].(string); ok {
			names = append(names, name)
		}
	}

	return names
}

func trace(prev prefixState, body map[string]any, history []message) (prefixState, PrefixReport) {
	field := "messages"
	if body["input"] != nil {
		field = "input"
	}

	data, err := json.Marshal(body[field])
	if err != nil || len(data) < 2 {
		return prev, PrefixReport{}
	}

	body[field] = json.RawMessage(data)
	data = data[:len(data)-1]

	var instructions []string

	for _, m := range history {
		if m.Role == "system" {
			instructions = append(instructions, m.Content)
		}
	}

	next := prefixState{model: digest([]any{body["model"], body["reasoning"], body["reasoning_effort"]}), tools: digest(body["tools"]), instructions: digest(instructions), key: digest(body["prompt_cache_key"]), history: sha256.Sum256(data), size: len(data)}

	next.names = toolNames(body["tools"])

	report := PrefixReport{
		Known: true, First: prev.size == 0, Model: prev.model == next.model, Tools: prev.tools == next.tools,
		Instructions: prev.instructions == next.instructions, Key: prev.key == next.key,
		AppendOnly: len(data) >= prev.size && sha256.Sum256(data[:prev.size]) == prev.history,
	}
	if !report.First && !report.Tools {
		for _, name := range next.names {
			if !slices.Contains(prev.names, name) {
				report.Added = append(report.Added, name)
			}
		}

		for _, name := range prev.names {
			if !slices.Contains(next.names, name) {
				report.Removed = append(report.Removed, name)
			}
		}
	}

	return next, report
}
