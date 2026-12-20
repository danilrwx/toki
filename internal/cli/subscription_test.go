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
	c.setInput("/usage")

	cmd := c.key(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("no check")
	}

	if duplicate := c.showUsage(); duplicate != nil {
		t.Fatal("overlapping quota checks")
	}

	c.Update(cmd())

	if len(c.thread) != 1 || !strings.Contains(c.thread[0].text, "Subscription\n5h 75% left") || strings.Contains(c.thread[0].text, "Checking") {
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
	if c.showUsage() != nil || c.checkingLimits != nil || len(c.thread) != 1 {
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

	if len(c.thread) != 0 || !strings.Contains(c.status(), "Codex · 7d 92% left") {
		t.Fatal(c.status())
	}

	if c.pollLimits(now.Add(59*time.Second), time.Minute) != nil || c.pollLimits(now.Add(4*time.Minute), 5*time.Minute) != nil {
		t.Fatal("early refresh")
	}

	cmd = c.pollLimits(now.Add(5*time.Minute), 5*time.Minute)
	if cmd == nil || c.showUsage() != nil {
		t.Fatal("missing refresh or duplicate /usage")
	}

	c.Update(cmd())

	if len(c.thread) != 1 || !strings.Contains(c.thread[0].text, "7d 92% left") {
		t.Fatal("/usage did not join")
	}

	c.setInput("/settings quota")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.cfg.refreshLimits() || c.pollLimits(now.Add(time.Hour), time.Minute) != nil {
		t.Fatal("refresh not disabled")
	}
}
