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

package cli

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
)

func TestFinishJoinsSessionWriter(t *testing.T) {
	c := testChat(t)

	for _, kind := range []operation{answering, refreshingCache, generatingBrief} {
		started := make(chan struct{})
		done := make(chan struct{})

		cmd := c.begin(kind, func(ctx context.Context) tea.Msg { close(started); <-ctx.Done(); close(done); return nil })
		go cmd()

		<-started
		c.finish()

		select {
		case <-done:
		default:
			t.Fatal("writer still running")
		}

		if c.cancel != nil || c.operation != idle {
			t.Fatal("not idle")
		}
	}

	dropped := c.begin(answering, func(context.Context) tea.Msg { t.Fatal("started after shutdown"); return nil })
	c.finish()
	dropped()
}

func TestEditPreservesAttachments(t *testing.T) {
	c := testChat(t)
	if err := json.Unmarshal([]byte(`{"messages":[{"role":"system"},{"role":"user","content":"look","images":["fixture"]},{"role":"assistant","content":"ok"}]}`), c.session); err != nil {
		t.Fatal(err)
	}

	c.pick("edit")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.editor.Value() != "look" || len(c.images) != 1 || c.images[0] != "fixture" {
		t.Fatal("lost image")
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	original, _ := c.session.Input(1)
	if original.Images[0] != "fixture" {
		t.Fatal("edit mutated original")
	}
}

func TestInjectedQuotaReader(t *testing.T) {
	c := testChat(t)
	c.cfg.Models["main"] = agent.Model{ChatGPT: true}
	c.readLimits = func(context.Context) (agent.Limits, error) {
		return agent.Limits{Weekly: agent.Quota{Remaining: 42, Seen: time.Now()}}, nil
	}
	cmd := c.showUsage()
	c.Update(cmd())

	if c.codexLimits.Weekly.Remaining != 42 {
		t.Fatal("quota not recorded")
	}
}
