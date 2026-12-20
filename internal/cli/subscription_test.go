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

	if duplicate := c.openStatus(""); duplicate != nil {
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
	if c.openStatus("") != nil || c.checkingLimits != nil || len(c.thread) != 0 {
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
	if cmd == nil || c.openStatus("") != nil {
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
			if lipgloss.Width(screen) > width || lipgloss.Height(screen) != 36 {
				t.Fatal(screen)
			}

			c.statsPanel.offset = 12
			screen += "\n" + ansi.Strip(c.View())
			c.statsPanel.offset = 0

			for _, want := range []string{"Last turn", "Session", "563K", "562.5K", "463", "563.1K", "609", "~$0.018000"} {
				if !strings.Contains(screen, want) {
					t.Fatalf("width %d missing %q:\n%s", width, want, screen)
				}
			}

			if lipgloss.Width(screen) > width || lipgloss.Height(screen) != 72 {
				t.Fatal(screen)
			}
		}
	}
}

func TestStatusSubscriptionCard(t *testing.T) {
	now := time.Now()
	s := statusCard{model: "fixture", at: now, used: 512, window: 1024, source: "ChatGPT", limits: agent.Limits{Weekly: agent.Quota{Remaining: 92, Seen: now, Reset: now.Add(time.Hour)}}}

	text := ansi.Strip(s.render(74, "Last turn", s.turn))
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

	for _, label := range []string{"Session", "Today", "7 days", "30 days", "All time", "Savings", "Session"} {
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

func TestStatusKeepsFullModelIDs(t *testing.T) {
	name := "flant/team/claude-sonnet-4-5-20250929"
	u := agent.Usage{Requests: 1, Input: 14529663, Output: 12710, Cached: 14147111, Complete: true, CacheKnown: true}

	a := agent.Activity{Total: u, Models: map[string]agent.Usage{name: u}}
	for _, width := range []int{40, 60, 72, 98} {
		rows := modelTable(a, width)

		text := strings.Join(rows, "\n")
		for _, want := range []string{name, "14.5M", "395.3K", "12.7K"} {
			if !strings.Contains(text, want) {
				t.Fatal(text)
			}
		}

		for _, row := range rows {
			if ansi.StringWidth(row) > width {
				t.Fatal(width, row)
			}
		}

		if width >= 60 && strings.Index(rows[0], "Total")+len("Total") != strings.Index(rows[len(rows)-1], "14.5M")+len("14.5M") {
			t.Fatal(text)
		}

		card := statusCard{model: name, effort: "medium"}
		if !strings.Contains(ansi.Strip(card.render(width, "Last turn", card.turn)), name) {
			t.Fatal(card.render(width, "Last turn", card.turn))
		}
	}
}

func TestStatusTabsBackwards(t *testing.T) {
	for _, pair := range [][2]tea.KeyType{{tea.KeyLeft, tea.KeyRight}, {tea.KeyShiftTab, tea.KeyTab}} {
		c := testChat(t)
		c.openStatus("")

		initial := ansi.Strip(c.statsPanel.tabs(76))
		for _, label := range []string{"Savings", "All time", "30 days", "7 days", "Today", "Session"} {
			c.Update(tea.KeyMsg{Type: pair[0]})

			tabs := ansi.Strip(c.statsPanel.tabs(76))
			if !strings.Contains(tabs, "[ "+label+" ]") || strings.Index(initial, label) != strings.Index(tabs, label) {
				t.Fatal(label, tabs)
			}

			c.Update(tea.KeyMsg{Type: pair[1]})
			c.Update(tea.KeyMsg{Type: pair[0]})

			if tabs != ansi.Strip(c.statsPanel.tabs(76)) {
				t.Fatal("navigation is not reversible")
			}
		}
	}
}

func TestStatusSharedFrameAndTokenUnits(t *testing.T) {
	c := testChat(t)
	c.agent.Session().Total = agent.Usage{Input: 18803170, Cached: 18411011, Output: 1430, Requests: 42, Complete: true, CacheKnown: true}
	c.openStatus("")

	for _, width := range []int{80, 132} {
		c.Update(tea.WindowSizeMsg{Width: width, Height: 30})

		var top, bottom string

		for period := -1; period < len(periods); period++ {
			c.statsPanel.period = period
			screen := ansi.Strip(c.View())

			rows := strings.Split(screen, "\n")
			if period < 0 {
				top, bottom = rows[1], rows[28]
			}

			if rows[1] != top || rows[28] != bottom || !strings.Contains(screen, "392.2K") || !strings.Contains(screen, "18.4M") || lipgloss.Width(screen) > width {
				t.Fatal(screen)
			}
		}
	}
}

func TestFullScreenStatusRestoresDraft(t *testing.T) {
	c := testChat(t)
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 38})
	c.message("", strings.Repeat("older\n", 60)+"recent reply")
	c.setInput("my draft")
	c.layout()
	before := ansi.Strip(c.View())
	c.openStatus("")

	rows := strings.Split(ansi.Strip(c.View()), "\n")
	if len(rows) != 38 || strings.Contains(c.View(), "my draft") || !strings.Contains(rows[37], "Esc back") || strings.Contains(c.View(), "recent reply") {
		t.Fatal(strings.Join(rows, "\n"))
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if ansi.Strip(c.View()) != before {
		t.Fatal("status moved the transcript")
	}
}

func TestStatusSavings(t *testing.T) {
	c := testChat(t)
	c.agent.Session().Total = agent.Usage{Input: 1000, Requests: 2, Cached: 750, CacheWrite: 50, Complete: true, CacheKnown: true}
	c.setInput("/status savings")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	p := c.statsPanel
	if p == nil || p.savings == nil || p.loaded {
		t.Fatal("expected local savings tab")
	}

	*p.savings = agent.ContextStats{MeasuredResults: 2, Results: 3, OriginalBytes: 4096, ProjectedBytes: 1024, FilteredResults: 1, Repeats: 1}
	for _, width := range []int{32, 52, 70, 80, 120} {
		screen := ansi.Strip(p.view(width, 28))
		if lipgloss.Width(screen) > width || lipgloss.Height(screen) != 28 {
			t.Fatal(screen)
		}

		for _, label := range []string{"Savings", "2 / 3", "4.0 KiB", "1.0 KiB", "75.0%", "Cache write", "200", "750"} {
			if !strings.Contains(screen, label) {
				t.Fatal(label, screen)
			}
		}
	}

	p.card.total.CacheKnown = false

	*p.savings = agent.ContextStats{Results: 3}
	if v := ansi.Strip(p.view(80, 28)); strings.Contains(v, "%") || !strings.Contains(v, "No original sizes recorded") {
		t.Fatal(v)
	}
}
