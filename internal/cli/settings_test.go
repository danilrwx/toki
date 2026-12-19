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
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSettingsMenu(t *testing.T) {
	c := testChat(t)
	press := func(key tea.KeyType) tea.Cmd { _, cmd := c.Update(tea.KeyMsg{Type: key}); return cmd }

	c.setInput("/settings")
	press(tea.KeyEnter)

	if c.editor.Value() != settingsPrefix || !strings.Contains(c.View(), "keepalive") {
		t.Fatal(c.View())
	}

	c.setInput("/settings keep")
	press(tea.KeyEnter)

	if c.editor.Value() != "/settings keepalive " || c.selected != 1 || !strings.Contains(c.View(), "charges") {
		t.Fatal(c.View())
	}

	press(tea.KeyEsc)

	if c.cfg.Cache.Keepalive != nil || c.menu[c.selected].value != "/settings keepalive" {
		t.Fatal("Esc changed setting or lost selection")
	}

	press(tea.KeyEnter)
	press(tea.KeyUp)
	press(tea.KeyEnter)

	if c.cfg.Cache.Keepalive == nil || *c.cfg.Cache.Keepalive || c.cancel != nil {
		t.Fatal("keepalive not applied")
	}

	press(tea.KeyEnter)

	if c.selected != 0 {
		t.Fatal("current value not selected")
	}

	press(tea.KeyEsc)
	press(tea.KeyEsc)

	if c.editor.Value() != "" {
		t.Fatal("settings still open")
	}

	c.setInput("/settings after 10m")
	press(tea.KeyEnter)

	if c.cfg.Cache.After != 10*time.Minute {
		t.Fatal(c.cfg.Cache.After)
	}

	c.setInput("/settings environment none")
	press(tea.KeyEnter)

	if c.cfg.Bash.Inherit != "none" {
		t.Fatal(c.cfg.Bash.Inherit)
	}

	c.setInput("/settings mouse")

	if cmd := press(tea.KeyEnter); cmd == nil || cmd() != tea.DisableMouse() {
		t.Fatal("mouse not disabled")
	}

	c.setInput("/settings bash")
	press(tea.KeyEnter)

	if !c.expanded {
		t.Fatal("bash not expanded")
	}

	c.setInput("/settings model")
	press(tea.KeyEnter)

	if c.editor.Value() != "/model " {
		t.Fatal(c.View())
	}
}

func TestKeepaliveDelayLabel(t *testing.T) {
	c := testChat(t)
	c.setInput("/settings after")

	if !strings.Contains(c.View(), "Keepalive delay") || !strings.Contains(c.View(), "auto (4m)") || strings.Contains(c.View(), "inactive") {
		t.Fatal(c.View())
	}

	c.cfg.Cache.Retention = "24h"
	c.cfg.Cache.Keepalive = new(false)
	c.setInput("/settings delay")

	if !strings.Contains(c.View(), "auto (23h)") || !strings.Contains(c.View(), "inactive") {
		t.Fatal(c.View())
	}
}
