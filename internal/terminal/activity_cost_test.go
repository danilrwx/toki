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

package terminal

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
)

func TestModelTableEstimatedCosts(t *testing.T) {
	known := agent.Usage{Requests: 2, Input: 100, Complete: true, CostKnown: true, Cost: 0.125}
	unknown := agent.Usage{Requests: 1, Input: 20, Complete: true}

	activity := agent.Activity{Total: unknown, Models: map[string]agent.Usage{"model-known": known, "model-unknown": unknown}}
	for _, width := range []int{38, 60, 80} {
		rows := ModelTable(activity, width)

		text := strings.Join(rows, "\n")
		for _, want := range []string{"model-known", "model-unknown", "Est. cost", "~$0.125000", "—"} {
			if !strings.Contains(text, want) {
				t.Fatalf("width %d missing %q: %s", width, want, text)
			}
		}

		for _, row := range rows {
			if ansi.StringWidth(row) > width {
				t.Fatalf("width %d: %s", width, row)
			}
		}
	}
}
