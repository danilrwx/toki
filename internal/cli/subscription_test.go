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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/agent"
)

func TestCodexSubscription(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	t.Setenv("OPENAI_API_KEY", "not-for-codex")
	t.Setenv("http_proxy", "http://proxy.invalid:3128")
	t.Setenv("no_proxy", "localhost,127.0.0.1")

	script := `#!/bin/sh
[ "$1" = app-server ] && [ -z "$OPENAI_API_KEY" ] || exit 1
[ "$http_proxy" = http://proxy.invalid:3128 ] && [ "$no_proxy" = localhost,127.0.0.1 ] || exit 1
read -r init
case "$init" in *initialize*) ;; *) exit 1;; esac
echo '{"id":1,"result":{}}'
read -r notification
read -r query
case "$query" in *account/rateLimits/read*) ;; *) exit 1;; esac
echo '{"method":"notification"}'
echo '{"id":2,"result":{"accountId":"private-fixture","rateLimitsByLimitId":{"codex":{"primary":{"usedPercent":25,"windowDurationMins":300},"secondary":{"usedPercent":100,"windowDurationMins":10080}}}}}'
`
	if err := os.WriteFile(filepath.Join(home, "codex"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	c := testChat(t)
	c.cfg.Models["main"] = agent.Model{ID: "gpt-6.3-astra", Provider: "openai", ChatGPT: true}
	c.setInput("/status")

	cmd := c.key(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("no check")
	}

	if duplicate := c.showStatus(); duplicate != nil {
		t.Fatal("overlapping quota checks")
	}

	c.Update(cmd())

	if len(c.thread) != 0 || !strings.Contains(c.View(), "75% left") || strings.Contains(c.View(), "Checking") {
		t.Fatal("expected one combined report")
	}

	if !strings.Contains(c.status(), "75%") || !strings.Contains(c.status(), "0% left") || strings.Contains(c.View(), "private-fixture") || c.agent.Session().HasTurns() {
		t.Fatal(c.status())
	}
}

func TestCodexLegacyAndError(t *testing.T) {
	var in strings.Builder

	q, err := readLimits(strings.NewReader("{\"id\":1}\n"+`{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":14,"windowDurationMins":10080}}}}`), &in)
	if err != nil || q.Weekly.Remaining != 86 || !q.FiveHour.Seen.IsZero() {
		t.Fatal(err, q)
	}

	_, err = readLimits(strings.NewReader(`{"id":1,"error":{"message":"private-fixture"}}`), &in)
	if err == nil || strings.Contains(err.Error(), "private-fixture") {
		t.Fatal("unsafe failure")
	}
}

func TestUsageWithoutSubscription(t *testing.T) {
	c := testChat(t)
	if c.showStatus() != nil || c.checkingLimits != nil || len(c.thread) != 0 {
		t.Fatal("unexpected external lookup")
	}
}

func TestAutoSubscription(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)

	const stub = `#!/bin/sh
read -r init
echo '{"id":1,"result":{}}'
read -r notification
read -r query
echo '{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":8,"windowDurationMins":10080}}}}'
`
	if err := os.WriteFile(filepath.Join(home, "codex"), []byte(stub), 0o700); err != nil {
		t.Fatal(err)
	}

	c := testChat(t)

	now := time.Now()
	if c.pollLimits(now, time.Minute) != nil {
		t.Fatal("wrong provider")
	}

	c.cfg.Models["main"] = agent.Model{ID: "gpt-6.3-astra", Provider: "openai", ChatGPT: true}

	cmd := c.pollLimits(now, 5*time.Minute)
	if cmd == nil || c.pollLimits(now.Add(time.Hour), time.Minute) != nil {
		t.Fatal("missing or overlapping refresh")
	}

	c.Update(cmd())

	if len(c.thread) != 0 || !strings.Contains(c.status(), "7d 92% left") {
		t.Fatal(c.status())
	}

	if c.pollLimits(now.Add(59*time.Second), time.Minute) != nil || c.pollLimits(now.Add(4*time.Minute), 5*time.Minute) != nil {
		t.Fatal("early refresh")
	}

	cmd = c.pollLimits(now.Add(5*time.Minute), 5*time.Minute)
	if cmd == nil || c.showStatus() != nil {
		t.Fatal("missing refresh or duplicate /usage")
	}

	c.Update(cmd())

	if len(c.thread) != 0 || !strings.Contains(c.View(), "92% left") {
		t.Fatal("/usage did not join")
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})
	c.setInput("/settings quota")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.cfg.refreshLimits() || c.pollLimits(now.Add(time.Hour), time.Minute) != nil {
		t.Fatal("refresh not disabled")
	}
}

func TestStatusCommandAndAlias(t *testing.T) {
	for _, name := range []string{"/status", "/usage"} {
		c := testChat(t)
		c.agent.Session().Total = agent.Usage{Input: 563000, Cached: 562537, Output: 146, Requests: 2, Complete: true, CacheKnown: true, CostKnown: true, Cost: 0.018}
		c.setInput(name)

		if _, cmd := c.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil || len(c.thread) != 0 || c.statsPanel == nil || c.agent.Session().HasTurns() {
			t.Fatal("status should be local", name)
		}

		c.agent.Session().Total.Input = 1
		for _, width := range []int{100, 54, 38, 30} {
			c.Update(tea.WindowSizeMsg{Width: width, Height: 36})

			screen := ansi.Strip(c.View())
			for _, want := range []string{"Last turn", "Session", "563,000", "562,537", "463", "563,146", "609", "~$0.018000"} {
				if !strings.Contains(screen, want) {
					t.Fatalf("width %d missing %q:\n%s", width, want, screen)
				}
			}

			if lipgloss.Width(screen) > width || lipgloss.Height(screen) != 36 {
				t.Fatal(screen)
			}
		}
	}
}

func TestStatusSubscriptionCard(t *testing.T) {
	now := time.Now()
	s := statusCard{model: "fixture", at: now, used: 512, window: 1024, source: "ChatGPT", limits: agent.Limits{Weekly: agent.Quota{Remaining: 92, Seen: now, Reset: now.Add(time.Hour)}}}

	text := ansi.Strip(s.render(74))
	if !strings.Contains(text, "50.0% used") || !strings.Contains(text, "92% left · resets") || strings.Contains(text, "5h") || !strings.Contains(text, "No requests yet") {
		t.Fatal(text)
	}

	for _, row := range strings.Split(text, "\n") {
		if ansi.StringWidth(row) != 74 {
			t.Fatal("uneven frame", row)
		}
	}
}

func TestStatusTabs(t *testing.T) {
	c := testChat(t)
	c.setInput("/status")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	for _, label := range []string{"Session", "Today", "7 days", "30 days", "All time", "Session"} {
		if !strings.Contains(ansi.Strip(c.View()), "[ "+label+" ]") {
			t.Fatal(label, c.View())
		}

		c.key(tea.KeyMsg{Type: tea.KeyRight})
	}

	c.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})

	if !strings.Contains(ansi.Strip(c.View()), "This project") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.statsPanel != nil || len(c.thread) != 0 {
		t.Fatal("status leaked into chat")
	}
}
