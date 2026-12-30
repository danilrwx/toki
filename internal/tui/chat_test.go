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

package tui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/skills"
	"github.com/danilrwx/toki/internal/terminal"
)

func testChat(t *testing.T) *chat {
	t.Helper()

	cfg := config.File{Models: map[string]agent.Model{
		"main":   {ID: "model-primary", URL: "https://example.test"},
		"other":  {ID: "model-secondary", URL: "https://example.test"},
		"remote": {ID: "different", URL: "https://elsewhere.test"},
	}}
	c := &chat{ctx: t.Context(), cfg: cfg, agent: agent.New(cfg.Models["main"], nil, ""), composer: composer{editor: textarea.New()}, transcript: transcript{view: viewport.New(80, 16)}, workspace: skills.Workspace{Root: t.TempDir()}}

	c.cfg.Path = filepath.Join(c.workspace.Root, "config.yaml")
	if err := os.WriteFile(c.cfg.Path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	c.agent.Session().Alias = "main"
	c.editor.ShowLineNumbers = false
	c.editor.Prompt = inputPrompt
	c.Init()
	c.Update(tea.WindowSizeMsg{Width: 80, Height: 20})

	return c
}

func TestChatMenu(t *testing.T) {
	c := testChat(t)
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})

	if len(c.menu) != len(commands) || !strings.Contains(c.View(), "/model") {
		t.Fatal(c.View())
	}

	if c.menu[0].value != "/model" || c.menu[1].value != "/reasoning" {
		t.Fatal("model and reasoning should lead the menu")
	}

	press(tea.KeyTab)

	if c.editor.Value() != "/model " || len(c.menu) != 3 {
		t.Fatal(c.View())
	}

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("secondary")})
	press(tea.KeyEnter)

	if c.agent.Session().Alias != "other" || c.cancel != nil {
		t.Fatal("wrong model")
	}

	c.setInput("черновик")
	press(tea.KeyCtrlP)
	press(tea.KeyEsc)

	if c.editor.Value() != "черновик" {
		t.Fatal(c.editor.Value())
	}

	for _, cmd := range []string{"/unknown", "/skills", "/help", "/session", "/clear"} {
		c.setInput(cmd)
		press(tea.KeyEnter)

		if c.agent.Session().Alias != "other" || c.cancel != nil {
			t.Fatal(cmd)
		}
	}
}

func TestChatLayoutAndCancel(t *testing.T) {
	c := testChat(t)
	for _, w := range []int{90, 40, 18} {
		c.Update(tea.WindowSizeMsg{Width: w, Height: 12})

		for _, text := range []string{"/", "/model ", "one\ntwo", ""} {
			c.setInput(text)
			c.layout()

			if got := lipgloss.Height(c.View()); got != 12 {
				t.Fatalf("width %d: %d rows: %s", w, got, c.View())
			}
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	c.cancel = cancel
	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if ctx.Err() == nil {
		t.Fatal("turn not cancelled")
	}
}

func TestChatNewline(t *testing.T) {
	c := testChat(t)
	for _, msg := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("первая")}, {Type: tea.KeyCtrlJ}, {Type: tea.KeyRunes, Runes: []rune("вторая")}} {
		c.Update(msg)
		_ = c.View()
	}

	if view := c.View(); !strings.Contains(view, "первая") || !strings.Contains(view, "вторая") {
		t.Fatal(view)
	}
}

func TestChatWrappedDraft(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.QueueAltEnter = new(false)
	c.Update(tea.WindowSizeMsg{Width: 50, Height: 20})

	const first = "one two three four five six seven eight nine ten eleven twelve"
	for _, key := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune(first)},
		{Type: tea.KeyEnter, Alt: true},
		{Type: tea.KeyRunes, Runes: []rune("second")},
	} {
		c.Update(key)
		_ = c.View()
	}

	for _, width := range []int{50, 80, 32} {
		c.Update(tea.WindowSizeMsg{Width: width, Height: 20})

		view := ansi.Strip(c.View())
		if c.editor.Value() != first+"\nsecond" || !strings.Contains(view, "second") || !strings.Contains(view, "one two") {
			t.Fatalf("width %d: %s", width, view)
		}
	}
}

func TestMinimalPrompt(t *testing.T) {
	t.Setenv("TOKI_WELCOME", "0")
	c := testChat(t)

	rows := strings.Split(ansi.Strip(c.View()), "\n")
	if got := strings.TrimSpace(rows[len(rows)-2]); got != "┃" || strings.Join(strings.Fields(rows[len(rows)-1]), " ") != "model-primary · default —" {
		t.Fatalf("idle screen: %q", rows[len(rows)-2:])
	}
}

func TestBashDisplay(t *testing.T) {
	c := testChat(t)
	c.add("❯ check")
	c.Update(agent.ToolEvent{Name: "bash", Command: "ls"})
	c.Update(agent.ToolEvent{Name: "bash", Command: "pwd"})

	check := func(expanded bool) {
		t.Helper()

		v := c.View()
		if (!strings.Contains(v, "│ ×2 Bash") && !strings.Contains(v, "Bash  1/2")) || strings.Contains(v, `$ ls`) != expanded || strings.Contains(v, `$ pwd`) != expanded {
			t.Fatal(v)
		}
	}
	check(false)
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	check(true)
	c.add("done")
	c.add("❯ next")
	c.Update(agent.ToolEvent{Name: "bash", Command: "date"})
	c.execute("/bash")
	check(true)
	c.execute("/bash")
	check(false)

	if !strings.Contains(c.View(), "│ Bash") {
		t.Fatal(c.View())
	}
}

func TestChatRoles(t *testing.T) {
	c := testChat(t)
	c.message(inputPrompt, "проверь\nисторию")

	if !strings.HasPrefix(c.content, inputPrompt) || !strings.Contains(c.content, "\n┃ историю") {
		t.Fatal(c.content)
	}

	c.Update(agent.ToolEvent{Name: "bash", Command: "ls"})
	c.message("", "ответ\nещё")
	c.add("! error")

	view := ansi.Strip(c.View())
	for _, want := range []string{"┃ проверь", "  •        │ Bash", "  ответ", "  ещё", "! error"} {
		if !strings.Contains(view, want) {
			t.Fatal(view)
		}
	}
}

func TestSteeringInput(t *testing.T) {
	c := testChat(t)

	_ = c.send("start")
	defer c.cancel()

	enter := tea.KeyMsg{Type: tea.KeyEnter}

	c.setInput("/resume")
	c.key(enter)

	if c.steer.Len() != 0 {
		t.Fatal("queued local command")
	}

	c.setInput("только проверь")
	c.key(enter)

	if c.steer.Len() != 1 || c.editor.Value() != "" || !strings.Contains(c.View(), "только проверь") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	_, cmd := c.Update(result{err: context.Canceled})
	if cmd != nil || c.cancel != nil {
		t.Fatal("continued after cancellation")
	}
}

func TestAltUpEditsSinglePendingMessage(t *testing.T) {
	for _, kind := range []string{"queue", "steering"} {
		t.Run(kind, func(t *testing.T) {
			c := testChat(t)

			_ = c.send("start")
			defer c.cancel()

			if kind == "queue" {
				c.enqueue("edit me")
			} else {
				c.pushSteering("edit me")
			}

			c.setInput("draft")
			c.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})

			if c.queuePicker != nil || c.editor.Value() != "edit me" || len(c.queue) != 0 || c.steer.Len() != 0 || c.queueDraft == nil || c.queueDraft.Text != "draft" {
				t.Fatal(c.View())
			}
		})
	}
}

func TestQueuePickerEditMoveRemove(t *testing.T) {
	c := testChat(t)

	_ = c.send("start")
	defer c.cancel()

	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }

	c.setInput("first")
	press(tea.KeyEnter)
	c.setDraft(agent.Input{Text: "second", Images: []string{"data:image/png;base64,QQ=="}})
	c.enqueue("second")
	c.enqueue("third")
	c.setDraft(agent.Input{Text: "draft", Images: []string{"data:image/png;base64,Qg=="}})
	c.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})

	if v := ansi.Strip(c.View()); !strings.Contains(v, "Steering · first") || !strings.Contains(v, "Queue · third") {
		t.Fatal(v)
	}

	press(tea.KeyDelete) // Only the first steering message is removed.
	press(tea.KeyTab)    // Move second to steering, with its attachment.

	if c.steer.Len() != 1 || len(c.queue) != 1 || c.queue[0].Text != "third" {
		t.Fatal(c.View())
	}

	press(tea.KeyTab) // Move it back, at the end of Queue.
	press(tea.KeyEnter)

	if c.queuePicker != nil || c.editor.Value() != "second" || len(c.queue) != 1 || !slices.Equal(c.images, []string{"data:image/png;base64,QQ=="}) {
		t.Fatal(c.View())
	}

	c.enqueue("second edited")

	if c.editor.Value() != "draft" || !slices.Equal(c.images, []string{"data:image/png;base64,Qg=="}) || len(c.queue) != 2 || c.queue[1].Text != "second edited" || len(c.history) != 1 {
		t.Fatal(c.View())
	}
}

func TestQueuePickerReorder(t *testing.T) {
	c := testChat(t)

	_ = c.send("start")
	defer c.cancel()

	c.pushSteering("one")
	c.pushSteering("two")
	c.enqueue("three")
	c.enqueue("four")
	c.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})

	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }
	press(tea.KeyCtrlDown)
	press(tea.KeyCtrlDown) // Stop at the end of Steering.
	press(tea.KeyDown)
	press(tea.KeyDown)
	press(tea.KeyCtrlUp)
	press(tea.KeyCtrlUp) // Stop at the start of Queue.

	if got := c.steer.Take(); len(got) != 2 || got[0].Text != "two" || got[1].Text != "one" {
		t.Fatalf("steering: %v", got)
	}

	press(tea.KeyEnter)

	if c.editor.Value() != "four" || len(c.queue) != 1 || c.queue[0].Text != "three" {
		t.Fatal(c.View())
	}
}

func TestQueuePickerDoesNotActOnAcceptedSteering(t *testing.T) {
	for _, key := range []tea.KeyType{tea.KeyEnter, tea.KeyDelete, tea.KeyTab, tea.KeyCtrlDown} {
		c := testChat(t)
		_ = c.send("start")
		c.pushSteering("accepted")
		c.enqueue("next")
		c.setInput("draft")
		c.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})

		c.steer.Take()
		c.Update(tea.KeyMsg{Type: key})

		if c.queuePicker == nil || c.editor.Value() != "draft" || c.steer.Len() != 0 || len(c.queue) != 1 || c.queue[0].Text != "next" || len(c.history) != 2 {
			t.Fatal(c.View())
		}

		c.Update(tea.KeyMsg{Type: tea.KeyEsc})

		if c.queuePicker != nil || c.stopping || c.editor.Value() != "draft" {
			t.Fatal(c.View())
		}

		c.cancel()
	}
}

func TestTurnStats(t *testing.T) {
	u := agent.Usage{Requests: 3, Input: 51100, Output: 55, Complete: true, CacheKnown: true}
	for cached, want := range map[int]string{0: "51.1K", 50288: "812", 51100: "0"} {
		u.Cached = cached
		if got := turnStats(2*time.Second, u); got != "2s (↑"+want+"/51.1K ↓55)" {
			t.Fatal(got)
		}
	}

	if got := turnStats(time.Second, agent.Usage{Input: 1, Output: 8, Complete: true}); got != "1s (↑—/1 ↓8)" {
		t.Fatal(got)
	}

	if got := turnStats(2*time.Second, agent.Usage{Input: 10}); got != "2s" {
		t.Fatal(got)
	}
}

func TestTokenCount(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1K", 2341: "2.3K", 999949: "999.9K", 999950: "1M", 1250000: "1.2M", 1600000000: "1.6B"} {
		if got := terminal.TokenCount(n); got != want {
			t.Errorf("%d: %s, want %s", n, got, want)
		}
	}
}

func TestClearScreen(t *testing.T) {
	c := testChat(t)

	_ = c.send("previous")
	defer c.cancel()

	c.Update(agent.ToolEvent{Name: "bash", Command: "old"})
	c.setInput("steer")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.setInput("draft")
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	c.Update(tea.WindowSizeMsg{Width: 60, Height: 16})

	if v := c.View(); strings.Contains(v, "previous") || strings.Contains(v, "Bash") || !strings.Contains(v, "draft") || !strings.Contains(v, "steer") || c.stopping {
		t.Fatal(v)
	}

	c.Update(agent.ToolEvent{Name: "bash", Command: "new"})
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})

	if v := c.View(); !strings.Contains(v, `$ old`) || !strings.Contains(v, `$ new`) {
		t.Fatal(v)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlO})

	if v := c.View(); strings.Contains(v, "previous") || !strings.Contains(v, "│ Bash") {
		t.Fatal(v)
	}
}

func TestWelcome(t *testing.T) {
	t.Setenv("TOKI_WELCOME", "1")

	c := testChat(t)
	if !strings.Contains(c.View(), "Toki") || lipgloss.Height(c.View()) != 20 {
		t.Fatal(c.View())
	}

	for range 6 {
		c.Update(blink{c.frame})
	}

	if c.frame != 7 || !c.showMascot() {
		t.Fatal(c.View())
	}

	c.Update(tea.WindowSizeMsg{Width: 31, Height: 8})

	if strings.Contains(c.View(), "Toki") || lipgloss.Height(c.View()) != 8 {
		t.Fatal(c.View())
	}

	c.Update(tea.WindowSizeMsg{Width: 80, Height: 20})

	checkPrompt := func(want string) {
		t.Helper()

		rows := strings.Split(ansi.Strip(c.View()), "\n")
		if len(rows) != c.height || strings.TrimSpace(rows[len(rows)-2]) != want || !strings.Contains(rows[len(rows)-1], "model-primary") {
			t.Fatal(c.View())
		}
	}
	checkPrompt("┃")

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("я")})
	c.Update(blink{7})

	if !c.showMascot() || !strings.Contains(c.View(), "Toki") || c.frame != 8 {
		t.Fatal(c.View())
	}

	checkPrompt("┃ я")
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlJ})

	if c.showMascot() || c.editor.Value() != "я\n" {
		t.Fatal(c.View())
	}

	c.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	checkPrompt("┃ я")

	if c.showMascot() {
		t.Fatal(c.View())
	}
}

func TestWelcomeWithoutStatusline(t *testing.T) {
	t.Setenv("TOKI_WELCOME", "1")
	c := testChat(t)
	c.cfg.UI.Statusline = config.Statusline{Left: []config.Widget{}, Right: []config.Widget{}}

	view := ansi.Strip(c.View())
	rows := strings.Split(view, "\n")

	if !strings.Contains(view, "Toki") || len(rows) != c.height || strings.TrimSpace(rows[len(rows)-1]) != "┃" {
		t.Fatal(view)
	}
}

func TestWelcomeLayout(t *testing.T) {
	t.Setenv("TOKI_WELCOME", "1")
	c := testChat(t)

	c.cfg.Version = strings.Repeat("v", 50)
	for _, size := range []struct {
		width, height int
		artRows       int
	}{
		{26, 10, 4}, {42, 11, 5}, {42, 20, 14}, {80, 16, 10}, {66, 20, 14}, {45, 22, 16}, {80, 23, 17},
	} {
		c.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})

		view := ansi.Strip(c.View())
		art := scaleIbis(midnightFrames[0], size.artRows)

		if lipgloss.Height(view) != size.height || lipgloss.Width(view) > size.width ||
			!strings.Contains(withoutWave(view), strings.TrimRight(art[size.artRows/2], " ")) || !strings.Contains(view, inputPrompt) || !strings.Contains(view, "Toki") {
			t.Fatalf("%dx%d:\n%s", size.width, size.height, view)
		}
	}
}

func TestWelcomeUpdateHint(t *testing.T) {
	t.Setenv("TOKI_WELCOME", "1")
	c := testChat(t)

	c.cfg.Version = "v1.0.0"
	if strings.Contains(c.View(), " update") {
		t.Fatal(c.View())
	}

	c.Update(updateReady("v1.1.0"))

	view := ansi.Strip(c.View())
	if !c.showMascot() || !strings.Contains(strings.Join(strings.Fields(view), " "), "Toki v1.0.0 "+welcomeUpdateHint()) {
		t.Fatal(view)
	}
}

func TestWelcomeAndUpdateSettings(t *testing.T) {
	t.Setenv("TOKI_WELCOME", "1")
	t.Setenv("TOKI_AUTO_UPDATE", "1")

	c := testChat(t)
	if c.autoUpdate() != nil {
		t.Fatal("dev build started update")
	}

	c.Update(tea.WindowSizeMsg{Width: 30, Height: 8})

	if _, cmd := c.Update(blink{c.frame}); cmd != nil {
		t.Fatal("invisible mascot still ticking")
	}

	c.Update(tea.WindowSizeMsg{Width: 80, Height: 20})

	if !c.showMascot() {
		t.Fatal("mascot did not resume")
	}

	c.setInput("/settings welcome")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.cfg.WelcomeEnabled() || c.welcome() != nil {
		t.Fatal("welcome still enabled")
	}

	c.cfg.Version = "v1.0.0"
	if c.autoUpdate() == nil {
		t.Fatal("no check scheduled")
	}

	c.setInput("/settings updates")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.cfg.UpdatesEnabled() || c.stopUpdate != nil {
		t.Fatal("check not cancelled")
	}

	c.setInput("draft")
	c.Update(updateNotice("Update failed · invalid release signature"))

	if !strings.Contains(c.View(), "invalid release signature") || c.editor.Value() != "draft" {
		t.Fatal(c.View())
	}

	t.Setenv("TOKI_WELCOME", "0")
	t.Setenv("TOKI_AUTO_UPDATE", "0")

	c.cfg.UI.Welcome = new(true)

	c.cfg.Update.Automatic = new(true)
	if c.cfg.WelcomeEnabled() || c.autoUpdate() != nil {
		t.Fatal("environment overrides ignored")
	}
}

func TestWelcomeAndUpdateConfig(t *testing.T) {
	t.Setenv("TOKI_WELCOME", "1")
	t.Setenv("TOKI_AUTO_UPDATE", "1")

	path := t.TempDir() + "/config.yaml"
	if err := os.WriteFile(path, []byte("ui: {welcome: false}\nupdate: {automatic: false}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := (config.Paths{}).Read(path)
	if err != nil || cfg.UpdatesEnabled() || cfg.WelcomeEnabled() {
		t.Fatal("ignored YAML", err)
	}
}

func TestModelPickerKeysAndClick(t *testing.T) {
	c := testChat(t)
	c.view.MouseWheelEnabled = true
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }

	c.setInput("unfinished draft")
	press(tea.KeyCtrlP)
	press(tea.KeyCtrlN)
	press(tea.KeyCtrlP)
	press(tea.KeyCtrlN)
	press(tea.KeyTab)

	if c.agent.Session().Alias != "main" || c.editor.Value() != "/model other" {
		t.Fatal(c.View())
	}

	press(tea.KeyEnter)

	if c.agent.Session().Alias != "other" || c.editor.Value() != "unfinished draft" {
		t.Fatal(c.View())
	}

	c.message("", strings.Repeat("long thread\n", 50))
	press(tea.KeyCtrlP)

	for i, line := range strings.Split(ansi.Strip(c.View()), "\n") {
		if strings.Contains(line, "model-primary") {
			for _, action := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
				c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: action, X: 5, Y: i})
			}

			break
		}
	}

	if c.agent.Session().Alias != "main" || c.editor.Value() != "unfinished draft" || c.drag != nil {
		t.Fatal(c.View())
	}
}

func TestContextUnits(t *testing.T) {
	c := testChat(t)

	c.agent.Session().PromptTokens = 138
	if !strings.Contains(c.status(), "138 tok") {
		t.Fatal(c.status())
	}

	m := c.cfg.Models["main"]
	m.ContextWindow = 272000
	c.cfg.Models["main"] = m

	c.agent.Session().PromptTokens = 138000
	if !strings.Contains(c.status(), "50.7%/272K") {
		t.Fatal(c.status())
	}

	c.agent.Session().PromptTokens = 300000
	if !strings.Contains(c.status(), "110.3%/272K") {
		t.Fatal(c.status())
	}
}

func TestContextReport(t *testing.T) {
	c := testChat(t)
	c.agent.Session().PromptTokens = 421024

	c.agent.Session().Cache = agent.CacheSample{Input: 421024, Read: 418088}
	if status := c.status(); !strings.Contains(status, "421K tok") || strings.Contains(status, "%") {
		t.Fatal(status)
	}

	c.setInput("/context")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if c.cancel != nil || c.agent.Session().HasTurns() {
		t.Fatal("context report started a turn")
	}

	for _, want := range []string{"Window · unknown", "421024 tokens", "418088 read + 2936 uncached", "bytes, not tokens"} {
		if !strings.Contains(ansi.Strip(c.View()), want) {
			t.Fatal(c.View())
		}
	}
}

func TestSubscriptionContextPercent(t *testing.T) {
	c := testChat(t)
	c.cfg.Context.Extended = new(true)
	m := agent.Model{ID: "gpt-6.3-astra", Provider: "openai", ChatGPT: true}
	c.cfg.Models["main"] = m
	c.agent.Session().PromptTokens = 453970

	c.agent.Session().Cache = agent.CacheSample{Input: 453970, Read: 450000, Output: 362}
	if got := c.status(); !strings.Contains(got, "~52.1%/872K") {
		t.Fatal(got)
	}

	if !strings.Contains(c.contextReport(), "Codex maximum, estimated") {
		t.Fatal(c.contextReport())
	}

	m.ContextWindow = 1000000

	c.cfg.Models["main"] = m
	if got := c.status(); !strings.Contains(got, "45.4%/1M") {
		t.Fatal(got)
	}
}

func TestLimitLabel(t *testing.T) {
	now := time.Now()

	limits := agent.Limits{FiveHour: agent.Quota{Remaining: 76, Seen: now, Reset: now.Add(time.Hour)}, Weekly: agent.Quota{Remaining: 0, Seen: now}}
	if got := formatLimits(limits, now, limitCompact); got != "5h 76% · 7d 0% left" {
		t.Fatal(got)
	}

	if got := formatLimits(limits, now.Add(16*time.Minute), limitDetail); !strings.Contains(got, "5h 76% left · resets") || strings.Contains(got, "7d") {
		t.Fatal(got)
	}

	if got := formatLimits(limits, now.Add(time.Hour), limitCompact); got != "" {
		t.Fatal(got)
	}
}

func TestSubscriptionFooter(t *testing.T) {
	c := testChat(t)
	c.cfg.Models["main"] = agent.Model{ID: "gpt-6.3-astra", Provider: "openai", ChatGPT: true}
	c.agent.Session().PromptTokens = 141712
	now := time.Now()
	c.codexLimits.Weekly = agent.Quota{Remaining: 92, Seen: now}

	c.width = 100
	if got := c.status(); !strings.HasSuffix(got, "7d 92% left") || strings.Contains(got, "5h") || ansi.StringWidth(got) != c.width {
		t.Fatal(got)
	}

	c.codexLimits.FiveHour = agent.Quota{Remaining: 75, Seen: now}
	for _, w := range []int{48, 60, 80, 120} {
		c.width = w

		got := c.status()
		if ansi.StringWidth(got) > w || !strings.Contains(got, "gpt-6.3-astra · default") || !strings.Contains(got, "~52.1%") || !strings.Contains(got, "75%") || !strings.Contains(got, "92%") {
			t.Fatal(w, got)
		}

		if w >= 60 && (!strings.Contains(got, "~52.1%/272K") || !strings.HasSuffix(got, "92% left")) {
			t.Fatal(w, got)
		}
	}
}

func TestClearKeepsScrollback(t *testing.T) {
	for _, body := range []string{"last old line", strings.Repeat("older\n", 80) + "last old line"} {
		c := testChat(t)
		c.view.MouseWheelEnabled = true
		c.message("", body)
		c.setInput("draft")

		checkPrompt := func(want string) {
			t.Helper()

			rows := strings.Split(ansi.Strip(c.View()), "\n")
			if len(rows) != c.height || strings.TrimSpace(rows[len(rows)-2]) != want {
				t.Fatal(c.View())
			}
		}
		key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }
		key(tea.KeyCtrlHome)
		key(tea.KeyCtrlL)

		checkPrompt("┃ draft")

		if v := c.View(); strings.Contains(v, "last old line") || !c.view.AtBottom() {
			t.Fatal(v)
		}

		c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})

		if !strings.Contains(c.View(), "last old line") || c.view.AtBottom() {
			t.Fatal(c.View())
		}

		checkPrompt("┃ draft")
		key(tea.KeyCtrlEnd)
		c.message("", "new reply")
		c.Update(tea.WindowSizeMsg{Width: 55, Height: 16})

		if v := c.View(); strings.Contains(v, "last old line") || !strings.Contains(v, "new reply") {
			t.Fatal(v)
		}

		key(tea.KeyPgUp)

		if !strings.Contains(c.View(), "last old line") {
			t.Fatal(c.View())
		}

		key(tea.KeyCtrlEnd)
		c.setInput("/clear")
		key(tea.KeyEnter)

		checkPrompt("┃")

		if strings.Contains(c.View(), "new reply") {
			t.Fatal(c.View())
		}

		key(tea.KeyPgUp)

		if !strings.Contains(c.View(), "new reply") {
			t.Fatal(c.View())
		}
	}
}

func TestClearDismissesWelcome(t *testing.T) {
	t.Setenv("TOKI_WELCOME", "1")
	c := testChat(t)

	if !c.showMascot() {
		t.Fatal(c.View())
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlL})

	rows := strings.Split(ansi.Strip(c.View()), "\n")
	if c.showMascot() || len(rows) != c.height || strings.TrimSpace(rows[len(rows)-2]) != "┃" {
		t.Fatal(c.View())
	}
}

func TestWorkingUsagePerRequest(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Statusline.Right = []config.Widget{config.WidgetContext, config.WidgetUsage}

	_ = c.send("work")
	defer c.finish()

	c.live = agent.Stats{
		Request: agent.Usage{Requests: 1, Input: 451000, Cached: 450188, Output: 320, Complete: true, CacheKnown: true},
		Turn:    agent.Usage{Requests: 1, Input: 451000, Cached: 450188, Output: 320, Complete: true, CacheKnown: true},
	}

	c.agent.Session().Total = agent.Usage{Requests: 58, Input: 26100000, Cached: 25900000, Output: 18800, Complete: true, CacheKnown: true}

	screen := ansi.Strip(c.View())
	if !strings.Contains(screen, " · ↑812/451K ↓320)") || !strings.Contains(screen, "Σ ↑200K/25.9M ↓18.8K") || strings.Contains(screen, "reasoning") {
		t.Fatal(screen)
	}

	if !strings.Contains(screen, "— · Σ ↑") || strings.Index(screen, "Σ ↑") < strings.LastIndex(screen, "┃") || strings.Count(screen, "25.9M") != 1 {
		t.Fatal(screen)
	}
}

func TestUsageFooterCountsAllTurns(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Statusline.Right = []config.Widget{config.WidgetContext, config.WidgetUsage}
	c.add("Resumed")

	c.agent.Session().Total = agent.Usage{Requests: 8, Input: 10000, Cached: 7000, Output: 120, Complete: true, CacheKnown: true}
	if !strings.Contains(ansi.Strip(c.View()), "Σ ↑3K/7K ↓120") {
		t.Fatal(c.View())
	}

	_ = c.send("work")
	defer c.finish()

	c.live.Turn = agent.Usage{Requests: 1, Input: 2000, Cached: 1500, Output: 15, Complete: true, CacheKnown: true}
	if !strings.Contains(ansi.Strip(c.View()), "Σ ↑3K/7K ↓120") {
		t.Fatal(c.View())
	}
}

func TestFooterUsesLastRowWithAndWithoutImage(t *testing.T) {
	c := testChat(t)
	c.message("", strings.Repeat("older\n", 60))
	c.setInput("caption")
	c.Update(terminal.ClipboardResult{Image: "fixture"})

	rows := strings.Split(ansi.Strip(c.View()), "\n")
	if len(rows) != c.height || !strings.Contains(rows[c.height-3], "[Image] · Enter Send") || !strings.Contains(rows[c.height-2], "┃ caption") || !strings.Contains(rows[c.height-1], "model-primary") {
		t.Fatal(c.View())
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEsc})

	rows = strings.Split(ansi.Strip(c.View()), "\n")
	if !strings.Contains(rows[c.height-1], "model-primary") || !strings.Contains(rows[c.height-2], "┃ caption") || strings.Contains(c.View(), "[Image]") {
		t.Fatal(c.View())
	}

	_ = c.send("next")
	defer c.finish()

	c.Update(terminal.ClipboardResult{Image: "fixture"})

	for _, height := range []int{20, 9, 6, 5} {
		c.Update(tea.WindowSizeMsg{Width: 70, Height: height})

		if got := lipgloss.Height(c.View()); got != height {
			t.Fatal(height, got, c.View())
		}
	}
}

func TestRestoredTurnFailure(t *testing.T) {
	c := testChat(t)
	if err := json.Unmarshal([]byte(`{"messages":[{"role":"system"},{"role":"user","content":"task"},{"role":"assistant","content":"[Turn interrupted. Check prior actions before continuing.]"}],"local_failures":[{"after":3,"text":"OpenAI Responses: server_error","ran_tool":true,"interrupted":true}]}`), c.agent.Session()); err != nil {
		t.Fatal(err)
	}

	c.showHistory()

	view := ansi.Strip(c.View())
	if !strings.Contains(view, "! OpenAI Responses: server_error · commands may already have run") || strings.Contains(view, "Turn interrupted") {
		t.Fatal(view)
	}
}

func TestWorkingHasNoBlankRowBeforeInput(t *testing.T) {
	c := testChat(t)
	c.message("", strings.Repeat("older\n", 70))

	_ = c.send("work")
	defer c.finish()

	c.Update(tea.KeyMsg{Type: tea.KeyPgUp})

	for _, image := range []bool{false, true} {
		if image {
			c.Update(terminal.ClipboardResult{Image: "fixture"})
			c.setInput("caption")
		}

		rows := strings.Split(ansi.Strip(c.View()), "\n")

		n := slices.IndexFunc(rows, func(row string) bool {
			return strings.IndexAny(row, "·✧✦✶") == 0 && strings.Contains(row, "… (")
		})
		if len(rows) != c.height || n < 0 || !strings.Contains(rows[n-1], "Ctrl+End") {
			t.Fatal(c.View())
		}

		if image {
			if !strings.Contains(rows[n+1], "[Image] · Enter Redirect") {
				t.Fatal(c.View())
			}

			n++
		}

		if !strings.HasPrefix(rows[n+1], "┃") {
			t.Fatal(c.View())
		}
	}
}

func TestPriceDisplayUsesTurnAndSession(t *testing.T) {
	request := agent.Usage{Requests: 1, Input: 563000, Cached: 562537, Output: 146, Complete: true, CacheKnown: true, CostKnown: true, Cost: 0.0004}

	turn := agent.Usage{Requests: 3, CostKnown: true, Cost: 0.0025}
	if got := ansi.Strip(answerStats(time.Second, agent.Stats{Request: request, Turn: turn})); got != "1s (↑463/563K ↓146) · ~$0.002500" {
		t.Fatal(got)
	}

	turn.CostKnown = false
	if got := answerStats(time.Second, agent.Stats{Request: request, Turn: turn}); strings.Contains(got, "$") {
		t.Fatal(got)
	}

	c := testChat(t)
	c.width = 110

	c.agent.Session().Total = agent.Usage{Requests: 20, Input: 10000, Output: 120, Complete: true, CostKnown: true, Cost: 0.1234}
	if got := c.status(); !strings.Contains(got, "~$0.1234") {
		t.Fatal(got)
	}

	c.agent.Session().Total.CostKnown = false
	if got := c.status(); strings.Contains(got, "$") || strings.Contains(got, "session") || strings.Contains(got, "ctx ") {
		t.Fatal(got)
	}
}

func TestUsageFooterRequiresCacheBreakdown(t *testing.T) {
	u := agent.Usage{Requests: 1, Input: 5600, Output: 14, Complete: true}
	if got := usageFooter(u); got != "" {
		t.Fatal(got)
	}

	u.CacheKnown = true
	if got := usageFooter(u); got != "Σ ↑5.6K/0 ↓14" {
		t.Fatal(got)
	}
}

func TestRestoreReplyStats(t *testing.T) {
	c := testChat(t)
	if err := json.Unmarshal([]byte(`{"messages":[{"role":"system"},{"role":"user","content":"first"},{"role":"assistant","content":"older"},{"role":"user","content":"second"},{"role":"assistant","content":"answer","local_reply_stats":{"elapsed":4000000000,"request":{"Requests":1,"Input":5219,"Cached":5100,"Output":120,"Complete":true,"CacheKnown":true},"turn":{"Requests":1,"Cost":0.0025,"CostKnown":true}}}]}`), c.agent.Session()); err != nil {
		t.Fatal(err)
	}

	c.showHistory()

	if got := ansi.Strip(c.View()); !strings.Contains(got, "4s (↑119/5.2K ↓120) · ~$0.002500") || strings.Count(got, "↓120") != 1 {
		t.Fatal(got)
	}
}

func TestSwitchProviderBeforeQueuedPrompt(t *testing.T) {
	c := testChat(t)
	_ = c.send("work")
	c.enqueue("next prompt")
	c.key(tea.KeyMsg{Type: tea.KeyCtrlP})
	c.setInput("/model remote")

	if view := c.View(); !strings.Contains(view, "remote") || strings.Contains(view, "Switch & share") || strings.Contains(view, "different connection") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.stopping || c.modelMenu() || c.nextModel != nil {
		t.Fatal("closing the picker affected the active turn")
	}

	c.key(tea.KeyMsg{Type: tea.KeyCtrlP})
	c.setInput("/model remote")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.modelMenu() || c.nextModel == nil || !c.nextModel.approved || c.agent.Session().Alias != "main" {
		t.Fatal("switch not approved and deferred until the turn ends")
	}

	c.finish()

	next := c.continueWork(true)
	defer c.finish()

	if next == nil || c.agent.Session().Alias != "remote" || c.nextModel != nil || len(c.queue) != 0 {
		t.Fatal("queued turn did not select the new provider")
	}
}

func TestModelPickerPersistsDefaultWithoutSwitching(t *testing.T) {
	c := testChat(t)
	path := filepath.Join(t.TempDir(), "config.yaml")

	original := []byte("# Keep this comment\ndefault: main\nmodels:\n  main: {id: model-primary, url: 'https://example.test'}\n  other: {id: model-secondary, url: 'https://example.test'}\n")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}

	c.cfg.Path = path
	c.setInput("/models other")

	if len(c.menu) != 1 {
		t.Fatal(c.View())
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlD})

	if c.cfg.Default != "other" || c.agent.Session().Alias != "main" || !strings.Contains(c.View(), "★") {
		t.Fatal(c.View())
	}

	if got, err := os.ReadFile(path); err != nil || string(got) != string(original) {
		t.Fatal("rewrote config", err)
	}

	cfg, err := (config.Paths{}).Read(path)
	if err != nil || cfg.Default != "other" {
		t.Fatal("preference did not survive reloading config", err)
	}

	if err := os.Remove(path + config.DefaultModelSuffix); err != nil {
		t.Fatal(err)
	}

	cfg, err = (config.Paths{}).Read(path)
	if err != nil || cfg.Default != "main" {
		t.Fatal("did not fall back to YAML", err)
	}
}

func TestClipLastAnswerFromHistory(t *testing.T) {
	c := testChat(t)
	if err := json.Unmarshal([]byte(`{"messages":[{"role":"system"},{"role":"user","content":"first"},{"role":"assistant","content":"**Markdown**\n\n`+"```go"+`\nx := 1\n`+"```"+`"},{"role":"user","content":"second"},{"role":"assistant","content":"[Turn interrupted. Check prior actions before continuing.]"}]}`), c.agent.Session()); err != nil {
		t.Fatal(err)
	}

	const want = "**Markdown**\n\n```go\nx := 1\n```"

	c.showHistory()

	copied := ""
	c.copyText = func(text string) error { copied = text; return nil }
	c.setInput("/clip")

	cmd := c.key(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("no copy command")
	}

	c.Update(cmd())

	if copied != want || !strings.Contains(c.View(), "Copied to clipboard") || c.cancel != nil {
		t.Fatal("copied something other than the last answer")
	}
}

func TestClipWithoutAnswer(t *testing.T) {
	c := testChat(t)

	c.copyText = func(string) error { t.Fatal("touched clipboard"); return nil }
	if cmd := c.execute("/clip"); cmd != nil || !strings.Contains(c.View(), "No answer to copy") {
		t.Fatal(c.View())
	}
}

func TestCopyCommandAndKeymap(t *testing.T) {
	c := testChat(t)

	const reply = "**Answer**\n\n```sh\necho ok\n```"

	c.lastAnswer = reply

	var copied string

	c.copyText = func(text string) error { copied = text; return nil }
	c.setInput("/copy")

	_, cmd := c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("missing clipboard command")
	}

	c.Update(cmd())

	if copied != reply {
		t.Fatal(copied)
	}

	copied = ""

	c.setInput("draft")

	_, cmd = c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}, Alt: true})
	if cmd == nil {
		t.Fatal("missing Alt+C")
	}

	c.Update(cmd())

	if copied != reply || c.editor.Value() != "draft" {
		t.Fatal(copied, c.editor.Value())
	}
}

func TestMidnightWelcome(t *testing.T) {
	t.Setenv("TOKI_WELCOME", "1")
	c := testChat(t)
	c.cfg.NoColor = true
	c.welcomeUpdate = welcomeUpdateHint()

	if len(midnightFrames) != 36 || midnightFrames[0] == midnightFrames[1] {
		t.Fatal("want all 36 Midnight ibis frames")
	}

	for _, size := range []struct{ width, height, birdWidth, birdHeight int }{
		{32, 13, 12, 6}, {42, 42, 39, 19}, {80, 26, 39, 19}, {62, 36, 59, 29}, {108, 50, 78, 38},
	} {
		c.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
		c.frame = 1

		first := c.View()

		for i, frame := range midnightFrames {
			art := scaleIbis(frame, size.birdHeight)
			view := c.View()

			if len(art) != size.birdHeight || lipgloss.Width(art[0]) != size.birdWidth ||
				lipgloss.Height(view) != size.height || lipgloss.Width(view) > size.width ||
				!strings.Contains(view, c.welcomeUpdate) || strings.ContainsRune(view, '\x1b') {
				t.Fatalf("bad layout for frame %d at %v:\n%s", i, size, view)
			}

			if !strings.Contains(withoutWave(view), strings.TrimRight(art[size.birdHeight/2], " ")) {
				t.Fatal("missing scaled ibis")
			}

			c.Update(blink{c.frame})
		}

		if view := c.View(); view != first {
			t.Fatal("animation did not loop")
		}
	}

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("я")})

	if !c.showMascot() || c.editor.Value() != "я" {
		t.Fatal("ibis should stay visible while typing")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	defer c.finish()

	if c.showMascot() || c.frame != 0 || !strings.Contains(c.View(), "я") {
		t.Fatal(c.View())
	}
}

func withoutWave(view string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(".:+*", r) {
			return ' '
		}

		return r
	}, view)
}

func TestWaveRowBehindIbis(t *testing.T) {
	if got := ansi.Strip(waveRow("⣿ ⠁", 7, func(int) byte { return ':' })); got != "::⣿:⠁::" {
		t.Fatal(got)
	}
}

func TestRipplesPropagateFromOneSource(t *testing.T) {
	const wide = 200

	bird := make([]string, 2*ibisHeight)
	lines, width := midnightLayers(0, bird, wide, 60)
	origin := (60-waveHeight)/2 + waveHeight - 1
	row := ansi.Strip(lines[origin])

	if len(lines) != 60 || width != wide || len(row) < wide/2+25 || row[wide/2] != '+' || row[wide/2-24] != '+' || row[wide/2+24] != '+' {
		t.Fatal(lines)
	}

	if ripple(0, 0, 3) != ' ' || ripple(4, 0, 3) != '+' || ripple(-4, 0, 3) != '+' {
		t.Fatal("rings did not move out from the center")
	}

	for _, pane := range [][2]int{{waveWidth - 1, 60}, {200, waveHeight - 1}} {
		lines, _ := midnightLayers(0, []string{"⣿"}, pane[0], pane[1])
		if !slices.Equal(lines, []string{"⣿"}) {
			t.Fatal(lines)
		}
	}
}

func TestWaveExpandsWithoutStretching(t *testing.T) {
	for frame := range midnightFrames {
		small, _ := midnightLayers(frame, nil, waveWidth, waveHeight)
		large, _ := midnightLayers(frame, nil, waveWidth+100, waveHeight+30)

		for y, line := range large {
			row := ansi.Strip(line)
			if strings.TrimSpace(row) == "" {
				t.Fatalf("blank wave row %d in frame %d", y, frame)
			}

			if i := y - 15; i >= 0 && i < len(small) {
				if strings.TrimRight(row[50:50+waveWidth], " ") != ansi.Strip(small[i]) {
					t.Fatalf("wave shifted at row %d in frame %d", y, frame)
				}
			}
		}
	}
}

func TestRipplesReachBothEdges(t *testing.T) {
	bird := make([]string, 2*ibisHeight)

	for _, cols := range []int{waveWidth, 128, 200, 320} {
		for frame := range midnightFrames {
			lines, _ := midnightLayers(frame, bird, cols, 60)
			left, right := false, false

			for _, line := range lines {
				row := ansi.Strip(line)
				left = left || len(row) > 0 && row[0] != ' '
				right = right || len(row) == cols && row[cols-1] != ' '
			}

			if !left || !right {
				t.Fatalf("wave does not reach both edges at width %d, frame %d", cols, frame)
			}
		}
	}
}

func TestScaleIbisEnlargesDots(t *testing.T) {
	var frame [ibisHeight][ibisWidth]rune

	frame[0][0] = 1
	if row := scaleIbis(frame, 2*ibisHeight)[0]; !strings.HasPrefix(row, "⠛ ") {
		t.Fatalf("top-left dot should become a 2×2 square, got %q", row)
	}
}

func TestScaleIbisEngravesOnlyEnlargedPlumage(t *testing.T) {
	// Use a solid patch where a neck strand crosses the interior, and
	// leave a blank row above it to check that etching adds no marks.
	var frame [ibisHeight][ibisWidth]rune

	for y := 9; y <= 16; y++ {
		for x := 17; x <= 29; x++ {
			frame[y][x] = 255
		}
	}

	native := scaleIbis(frame, ibisHeight)
	for y := 9; y <= 16; y++ {
		if row := []rune(native[y]); string(row[17:30]) != strings.Repeat("⣿", 13) {
			t.Fatal("native-size ibis lost dots")
		}
	}

	large := scaleIbis(frame, 2*ibisHeight)
	for y, line := range large {
		for x, ch := range []rune(line) {
			inside := y >= 18 && y < 34 && x >= 34 && x < 60
			if (ch != ' ') != inside {
				t.Fatalf("etching changed the outline at %d,%d", x, y)
			}
		}
	}

	if strings.Count(strings.Join(large, ""), "⣿") >= 16*26 {
		t.Fatal("enlarged neck has no feather detail")
	}
}

func TestCtrlZSuspendPreservesDraft(t *testing.T) {
	c := testChat(t)
	c.setInput("unfinished draft")
	c.key(tea.KeyMsg{Type: tea.KeyCtrlP})
	c.setInput("/model remote")

	_, cmd := c.Update(tea.KeyMsg{Type: tea.KeyCtrlZ})
	if cmd == nil {
		t.Fatal("Ctrl+Z returned no command")
	}

	if _, ok := cmd().(tea.SuspendMsg); !ok || !c.modelMenu() || c.draft == nil || c.draft.Text != "unfinished draft" {
		t.Fatal("Ctrl+Z did not suspend with the draft and model picker intact")
	}
}

func TestNoColor(t *testing.T) {
	c := testChat(t)
	c.cfg.NoColor = true
	c.message("!", "warning")

	c.agent.Session().Alias = "main"
	if view := c.View(); strings.ContainsRune(view, '\x1b') || !strings.Contains(view, "warning") {
		t.Fatal("expected unstyled warning")
	}
}

func TestNarrowFooterKeepsReasoning(t *testing.T) {
	c := testChat(t)

	c.width = 15
	if err := c.agent.SetEffort("high"); err != nil {
		t.Fatal(err)
	}

	if got := c.status(); !strings.HasPrefix(got, "model-") || !strings.HasSuffix(got, " high") || ansi.StringWidth(got) > c.width {
		t.Fatal(got)
	}
}

func TestJumpBetweenPrompts(t *testing.T) {
	c := testChat(t)
	c.setInput("draft")

	for _, prompt := range []string{"first", "second"} {
		c.message(inputPrompt, prompt)
		c.message("", "Working")
		c.Update(agent.ToolEvent{Name: "bash", Command: "pwd"})
		c.message("", strings.Repeat("details\n", 30))
	}

	for _, tc := range []struct {
		key   tea.KeyType
		index int
	}{{tea.KeyPgUp, 4}, {tea.KeyPgUp, 0}, {tea.KeyPgDown, 4}} {
		c.key(tea.KeyMsg{Type: tc.key, Alt: true})

		if c.view.YOffset != c.thread[tc.index].row || c.editor.Value() != "draft" {
			t.Fatal(tc, c.view.YOffset)
		}
	}

	c.key(tea.KeyMsg{Type: tea.KeyPgDown, Alt: true})

	if !c.view.AtBottom() {
		t.Fatal("not at latest answer")
	}
}

func TestContextTabs(t *testing.T) {
	c := testChat(t)
	c.execute("/context")

	for _, title := range []string{"Usage", "Cache", "Turns", "Context"} {
		c.key(tea.KeyMsg{Type: tea.KeyTab})

		if !strings.Contains(c.View(), "[ "+title+" ]") {
			t.Fatal(title, c.View())
		}
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.statsPanel != nil {
		t.Fatal("panel stayed open")
	}
}

func TestWidgetClick(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.Statusline = config.Statusline{Left: []config.Widget{config.WidgetGit}, Right: []config.Widget{config.WidgetContext}}
	c.git.branch = "界"
	c.agent.Session().PromptTokens = 123
	c.view.MouseWheelEnabled = true
	c.setInput("draft")

	rows := strings.Split(ansi.Strip(c.View()), "\n")
	if last := rows[len(rows)-1]; last != ansi.Strip(c.status()) || strings.HasPrefix(last, " ") || ansi.StringWidth(last) != c.width {
		t.Fatal(last)
	}

	c.mouse(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: c.width - 1, Y: c.height - 1})

	if c.statsPanel == nil || c.editor.Value() != "draft" {
		t.Fatal("context click lost draft or missed widget")
	}
}

func TestResumeTree(t *testing.T) {
	c := testChat(t)
	c.sessions = []agent.Summary{{ID: "child", Parent: "parent"}, {ID: "parent", Parent: "missing"}, {ID: "cycle", Parent: "cycle"}}
	c.setInput("/resume ")
	c.key(tea.KeyMsg{Type: tea.KeyShiftTab})

	if len(c.browser.menu) != 3 || c.browser.menu[0].value != "parent" || !strings.Contains(c.browser.menu[1].detail, "└─") {
		t.Fatal(c.browser.menu)
	}

	c.key(tea.KeyMsg{Type: tea.KeyShiftTab})

	if c.browser.menu[0].value != "child" {
		t.Fatal(c.browser.menu)
	}
}

func TestPromptGallery(t *testing.T) {
	c := testChat(t)
	c.cfg.Paths.Config = t.TempDir()

	c.cfg.Paths.Project = t.TempDir()
	if err := writePrompt(filepath.Join(c.cfg.Paths.Project, ".toki", "prompts", "local.md"), "---\nname: Fixture\n---\n!echo example"); err != nil {
		t.Fatal(err)
	}

	c.execute("/prompts")
	c.setInput("Fixture")
	c.key(tea.KeyMsg{Type: tea.KeySpace})

	if !strings.Contains(c.View(), "!echo example") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})
	c.key(tea.KeyMsg{Type: tea.KeyCtrlF})
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.editor.Value() != "Prompt: !echo example" || c.cancel != nil {
		t.Fatal(c.editor.Value())
	}

	c.execute("/prompts")

	if !strings.HasPrefix(c.menu[0].detail, "★ Fixture") {
		t.Fatal(c.menu)
	}
}

func TestQuitAliasBeforeQueue(t *testing.T) {
	c := testChat(t)
	c.setInput("/q")

	cmd := c.key(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("/q did not quit")
	}

	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("expected quit")
	}

	c.setInput("/qu")

	if len(c.menu) == 0 || c.menu[c.selected].value != "/queue" {
		t.Fatal(c.menu)
	}
}

func TestResumeRecapKeepsSelection(t *testing.T) {
	c := testChat(t)
	c.sessions = []agent.Summary{{ID: "first"}, {ID: "second"}}
	c.setInput("/resume ")
	c.browser.selected = 1

	cmd := c.key(tea.KeyMsg{Type: tea.KeyCtrlR})
	if cmd == nil || c.browser.preview == nil {
		t.Fatal("missing recap")
	}

	panel := c.browser.preview
	c.Update(recapResult{panel, recapText(agent.Recap{Prompt: "question", Answer: "reply"})})

	for _, w := range []int{80, 102} {
		c.Update(tea.WindowSizeMsg{Width: w, Height: 16})

		screen := ansi.Strip(c.View())
		if !strings.Contains(screen, "question") || !strings.Contains(screen, "reply") || !strings.HasPrefix(screen, "╭─ Toki") || strings.Contains(screen, "Sessions") != (w >= 96) {
			t.Fatal(screen)
		}
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})
	c.Update(recapResult{panel, "late"})

	if c.browser.preview != nil || c.browser.selected != 1 || c.editor.Value() != "/resume " {
		t.Fatal("lost selection")
	}
}

func TestContextualHints(t *testing.T) {
	c := testChat(t)
	for input, want := range map[string]string{"!pwd": "shared with the model", "!!pwd": "out of chat history"} {
		c.setInput(input)

		if !strings.Contains(c.editorHint(), want) {
			t.Fatal(c.View())
		}
	}

	c.setInput("please check")

	_ = c.send("work")
	defer c.finish()

	if !strings.Contains(c.editorHint(), "Ctrl+Q/Ctrl+Enter Queue") {
		t.Fatal(c.View())
	}
}

func TestSessionBrowser(t *testing.T) {
	c := testChat(t)
	c.sessions = []agent.Summary{{ID: "first"}, {ID: "second", Pinned: true, Title: "Pinned task", Running: true, Updated: time.Now()}}
	c.setInput("/resume ")

	if c.browser.menu[0].value != "second" || !strings.Contains(c.View(), "Unfinished") || !strings.Contains(c.View(), "Pinned (1)") {
		t.Fatal(c.View())
	}

	c.Update(tea.WindowSizeMsg{Width: 105, Height: 16})

	cmd := c.key(tea.KeyMsg{Type: tea.KeySpace})
	if cmd == nil || !strings.Contains(c.View(), "Pinned task") || !strings.Contains(c.View(), "Loading recap") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})
	c.key(tea.KeyMsg{Type: tea.KeyCtrlT})
	c.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("draft")})
	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.browser.renameID != "" || c.sessions[1].Title != "Pinned task" {
		t.Fatal(c.View())
	}
}

func TestToolInspector(t *testing.T) {
	c := testChat(t)

	c.statsPanel = &statsPanel{tools: &toolPanel{calls: []agent.ToolRecord{{Name: "bash", Command: "false", Output: "exit 1\nfixture\x1b[2J", Finished: &agent.ToolFinished{Elapsed: time.Second}}}}, period: -1}
	if strings.Contains(c.View(), "fixture") || !strings.Contains(c.View(), "○ Bash  false") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if !strings.Contains(c.View(), "fixture") || strings.Contains(c.View(), "\x1b[2J") {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.statsPanel == nil || strings.Contains(c.View(), "fixture") {
		t.Fatal(c.View())
	}
}

func TestContextBars(t *testing.T) {
	if contextBar(1, 0, 4) != "" || ansi.Strip(contextBar(50, 100, 4)) != "━━──" || ansi.Strip(contextBar(101, 100, 4)) != "━━━━" {
		t.Fatal("wrong capacity display")
	}

	c := testChat(t)
	c.cfg.Models["main"] = agent.Model{ID: "fixture", ContextWindow: 1000}
	c.agent.Session().PromptTokens = 250
	c.agent.Session().Estimated = true

	report := c.contextReport()
	for _, want := range []string{"estimated 250 tokens", "750 tokens left", "bytes, not tokens", "━━━━━━━─"} {
		if !strings.Contains(report, want) {
			t.Fatal(report)
		}
	}
}

func TestToolHalfPage(t *testing.T) {
	c := testChat(t)
	c.Update(tea.WindowSizeMsg{Width: 80, Height: 10})

	tools := &toolPanel{calls: make([]agent.ToolRecord, 11)}
	tools.calls[0].Output = strings.Repeat("row\n", 13) + "last"
	c.statsPanel = &statsPanel{tools: tools, period: -1}
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }
	press(tea.KeyCtrlD)

	if tools.selected != 4 {
		t.Fatal(tools.selected)
	}

	press(tea.KeyCtrlU)

	if tools.selected != 0 {
		t.Fatal(tools.selected)
	}

	press(tea.KeyEnter)

	for i, want := range []int{4, 7, 7, 3, 0} {
		if i < 3 {
			press(tea.KeyCtrlD)
		} else {
			press(tea.KeyCtrlU)
		}

		if strings.Contains(c.View(), "last") != (want == 7) || c.statsPanel.offset != want {
			t.Fatalf("step %d: offset %d, want %d", i, c.statsPanel.offset, want)
		}
	}
}

func TestSlashCommandNavigation(t *testing.T) {
	c := testChat(t)
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }

	for _, query := range []string{"/", "/mo", "/settings "} {
		c.setInput(query)
		n := len(c.menu)

		press(tea.KeyCtrlP)

		if n < 2 || c.selected != n-1 || c.editor.Value() != query {
			t.Fatal(query, c.View())
		}

		press(tea.KeyCtrlN)

		if c.selected != 0 || c.editor.Value() != query {
			t.Fatal(query, c.View())
		}
	}

	c.setInput("/nothing-matches")
	press(tea.KeyCtrlP)

	if c.editor.Value() != "/nothing-matches" {
		t.Fatal(c.View())
	}

	c.setInput("draft")
	press(tea.KeyCtrlP)

	if !c.modelMenu() {
		t.Fatal(c.View())
	}
}

func TestContextPanelLayout(t *testing.T) {
	c := testChat(t)
	c.cfg.Models["main"] = agent.Model{ID: "fixture", ContextWindow: 272000}
	c.agent.Session().PromptTokens = 7177
	c.openContext("")

	for _, width := range []int{102, 64, 40} {
		for tab := 0; tab < 4; tab++ {
			screen := ansi.Strip(c.statsPanel.view(width, 39))

			rows := strings.Split(screen, "\n")
			if len(rows) != 39 {
				t.Fatal(screen)
			}

			for i, row := range rows {
				if ansi.StringWidth(row) > width {
					t.Fatal(row)
				}

				if width >= 48 && i > 0 && i < 38 && ansi.StringWidth(row) != width {
					t.Fatal(row)
				}
			}

			if width >= 48 && (!strings.HasPrefix(rows[1], "╭─ Toki") || !strings.HasPrefix(rows[37], "╰")) {
				t.Fatal(screen)
			}

			if tab == 0 {
				paired := false

				for _, row := range rows {
					if strings.Contains(row, "Current history") && strings.Contains(row, "Largest projected entries") {
						paired = true
					}
				}

				if paired != (width == 102) {
					t.Fatal(screen)
				}

				if !strings.Contains(screen, "264823 tokens left") {
					t.Fatal(screen)
				}
			}

			c.contextKey("tab")
		}
	}
}

func TestChoicePanelBounds(t *testing.T) {
	c := testChat(t)

	c.view.MouseWheelEnabled = true
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 16}, {Width: 48, Height: 10}, {Width: 42, Height: 10}} {
		c.Update(size)

		for _, cmd := range []string{settingsPrefix, "/model ", "/resume "} {
			c.setInput(cmd)

			rows := strings.Split(ansi.Strip(c.View()), "\n")
			if len(rows) != size.Height {
				t.Fatal(rows)
			}

			if size.Width >= 48 && (!strings.HasPrefix(rows[0], "╭─ Toki · ") || !strings.HasPrefix(rows[size.Height-3], "╰")) {
				t.Fatal(rows)
			}

			for _, row := range rows {
				if ansi.StringWidth(row) > size.Width {
					t.Fatal(row)
				}
			}

			if cmd == settingsPrefix {
				c.selected = len(c.menu) - 1
				visible := strings.Split(ansi.Strip(c.View()), "\n")

				y := 2
				if strings.Contains(visible[y], "──") {
					y++
				}

				c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 4, Y: y})

				if !strings.Contains(visible[y], settingLabels[strings.TrimPrefix(c.menu[c.selected].value, settingsPrefix)]) {
					t.Fatal(c.selected, c.View())
				}
			}
		}
	}
}

func TestPanelNavigationAliases(t *testing.T) {
	c := testChat(t)
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }
	pair := func(index func() int) {
		t.Helper()
		press(tea.KeyCtrlN)

		if index() != 1 {
			t.Fatal(c.View())
		}

		press(tea.KeyCtrlP)

		if index() != 0 {
			t.Fatal(c.View())
		}
	}
	tools := &toolPanel{calls: []agent.ToolRecord{{Output: strings.Repeat("result\n", 40)}, {}}}
	c.statsPanel = &statsPanel{tools: tools, period: -1}

	pair(func() int { return tools.selected })
	press(tea.KeyEnter)
	pair(func() int { return c.statsPanel.offset })
	press(tea.KeyEsc)
	press(tea.KeyEsc)
	c.openStatuslineEditor()
	pair(func() int { return c.statuslineEdit.index })
	press(tea.KeyEsc)
	c.message("", "find one")
	c.message("", "find two")
	c.setInput("/search find")
	press(tea.KeyEnter)
	pair(func() int { return c.selected })
	press(tea.KeyEsc)
	c.openContext("")
	pair(func() int { return c.statsPanel.offset })
}

func TestResumeTreeBranches(t *testing.T) {
	c := testChat(t)
	c.sessions = []agent.Summary{{ID: "leaf", Title: "Fix", Parent: "left"}, {ID: "left", Title: "API", Parent: "root"}, {ID: "right", Title: "UI", Parent: "root"}, {ID: "root", Title: "Plan"}}
	c.setInput("/resume ")

	tab := func() { c.key(tea.KeyMsg{Type: tea.KeyShiftTab}) }
	tab()

	for i, label := range []string{"Plan", "├─ API", "│  └─ Fix", "└─ UI"} {
		if !strings.HasPrefix(c.browser.menu[i].detail, label) {
			t.Fatal(c.browser.menu)
		}
	}

	if c.browser.selected != 2 || !strings.Contains(c.View(), "Parent: #left API") {
		t.Fatal(c.View())
	}

	c.setInput("/resume Fix")

	if len(c.browser.menu) != 1 || !strings.HasPrefix(c.browser.menu[0].detail, "↳ Fix") {
		t.Fatal(c.browser.menu)
	}

	c.setInput("/resume ")
	tab()

	if c.browser.menu[c.browser.selected].value != "root" {
		t.Fatal(c.browser.menu)
	}
}

func TestTreeTitleAndIDFit(t *testing.T) {
	c := testChat(t)
	c.sessions = []agent.Summary{{ID: "session12345", Title: strings.Repeat("界", 30) + " конец"}}
	c.setInput("/resume ")
	c.key(tea.KeyMsg{Type: tea.KeyShiftTab})

	for _, width := range []int{32, 48, 96, 120} {
		c.Update(tea.WindowSizeMsg{Width: width, Height: 16})
		screen := ansi.Strip(c.View())

		rows := strings.Split(screen, "\n")
		if len(rows) != 16 || !strings.Contains(rows[2], "#12345") || !strings.Contains(screen, "конец") {
			t.Fatal(screen)
		}

		for _, row := range rows {
			if ansi.StringWidth(row) > width {
				t.Fatal(row)
			}
		}
	}

	c.browser.preview = &sessionPreview{recap: "Preview"}
	if !strings.Contains(ansi.Strip(c.View()), "#12345") {
		t.Fatal(c.View())
	}
}

func TestTreeRootColumns(t *testing.T) {
	c := testChat(t)
	updated := time.Date(2026, time.March, 9, 15, 4, 0, 0, time.Local)
	c.sessions = []agent.Summary{{ID: "10181", Title: "hi", Current: true, Updated: updated, Alias: "main"}, {ID: "29278", Title: "ф /status", Alias: "модель界", Updated: updated}, {ID: "97837", Title: "test", Pinned: true, Alias: "other", Updated: updated}}
	c.setInput("/resume ")
	c.key(tea.KeyMsg{Type: tea.KeyShiftTab})

	c.browser.selected = 1
	for _, width := range []int{189, 80, 40} {
		c.Update(tea.WindowSizeMsg{Width: width, Height: 16})
		screen := ansi.Strip(c.View())

		rows := strings.Split(screen, "\n")[2:5]
		if strings.Contains(screen, "◆") || !strings.Contains(rows[0], "● hi") || !strings.Contains(rows[1], "❯ ф /status") || !strings.Contains(rows[2], "★ test") {
			t.Fatal(screen)
		}

		col := -1

		for _, row := range rows {
			before, _, ok := strings.Cut(row, "#")
			if !ok || col >= 0 && ansi.StringWidth(before) != col || strings.Contains(row, "09 Mar 15:04") != (width >= 80) {
				t.Fatal(screen)
			}

			col = ansi.StringWidth(before)
		}

		if strings.Contains(rows[1], "модель界") != (width >= 80) {
			t.Fatal(screen)
		}
	}
}

func TestStartupPicker(t *testing.T) {
	home := t.TempDir()

	base, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}

	saved, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close()

	a, err := saved.Start(agent.Model{ID: "fixture"}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	if err := a.IncludeLocal("fixture", "done"); err != nil {
		t.Fatal(err)
	}

	list, err := base.List()
	if err != nil {
		t.Fatal(err)
	}

	p := newStartupPicker(t.Context(), base, list, "")
	c := p.c
	p.Update(tea.WindowSizeMsg{Width: 90, Height: 18})

	key := func(k tea.KeyType) tea.Cmd { _, cmd := p.Update(tea.KeyMsg{Type: k}); return cmd }
	if !strings.Contains(p.View(), "Local Bash") || key(tea.KeyEnter) != nil || !strings.Contains(p.View(), "open elsewhere") {
		t.Fatal(p.View())
	}

	if key(tea.KeyEsc) == nil || p.selected != nil {
		t.Fatal("Esc selected a session")
	}

	saved.Close()
	key(tea.KeyTab)
	p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("fixture-missing")})

	if len(c.menu) != 0 {
		t.Fatal(p.View())
	}

	key(tea.KeyCtrlU)

	if cmd := key(tea.KeyCtrlR); cmd != nil {
		p.Update(cmd())
		key(tea.KeyEsc)
	} else {
		t.Fatal("missing preview")
	}

	if key(tea.KeyEnter) == nil || p.selected == nil || p.selected.ID() != saved.ID() {
		t.Fatal(p.View())
	}

	p.selected.Close()

	if list, err := base.List(); err != nil || len(list) != 1 {
		t.Fatal(err, len(list))
	}
}

func TestSessionBrowserHosts(t *testing.T) {
	c := testChat(t)
	c.sessions = []agent.Summary{{ID: "chat-1", Title: "one"}, {ID: "chat-2", Title: "two"}}
	c.setInput("/resume ")
	p := newStartupPicker(t.Context(), c.agent.Session(), c.sessions, "")
	p.Update(tea.WindowSizeMsg{Width: c.width, Height: c.height})

	for _, msg := range []tea.KeyMsg{{Type: tea.KeyCtrlN}, {Type: tea.KeyShiftTab}, {Type: tea.KeyCtrlP}, {Type: tea.KeyPgDown}, {Type: tea.KeyCtrlT}, {Type: tea.KeyRunes, Runes: []rune("title")}, {Type: tea.KeyEsc}, {Type: tea.KeyRunes, Runes: []rune("two")}, {Type: tea.KeyCtrlU}, {Type: tea.KeySpace}, {Type: tea.KeyCtrlN}, {Type: tea.KeyEsc}} {
		c.key(msg)
		p.Update(msg)

		if c.browser.selectedID() != p.c.selectedID() || c.browser.query != p.c.query || !strings.HasPrefix(c.View(), p.View()) {
			t.Fatalf("%s: %s vs %s", msg, c.View(), p.View())
		}
	}

	if c.editor.Value() != "/resume " || len(c.browser.menu) != 2 {
		t.Fatal("filter clear left browser")
	}
}

func TestBrowserOwnsFilterAndIsolatesPreview(t *testing.T) {
	c := testChat(t)
	c.sessions = []agent.Summary{{ID: "chat-42", Title: "project"}}
	c.setInput("/resume ")
	c.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("proj")})

	if c.editor.Value() != "/resume " || c.browser.query != "proj" || c.browser.selectedID() != "chat-42" {
		t.Fatal("filter leaked into composer")
	}

	c.key(tea.KeyMsg{Type: tea.KeyCtrlR})
	p := c.browser.preview
	c.key(tea.KeyMsg{Type: tea.KeyEsc})
	c.key(tea.KeyMsg{Type: tea.KeyEsc})
	c.Update(recapResult{p, "late"})

	if c.browser != nil || c.editor.Value() != "" || c.statsPanel != nil {
		t.Fatal("stale preview restored")
	}

	c.images = []string{"attachment"}
	c.setInput("/resume ")

	if c.browser != nil {
		t.Fatal("opened over an attachment")
	}
}

func TestQueuePickerClosesAfterLastDelivery(t *testing.T) {
	c := testChat(t)
	_ = c.send("start")
	c.pushSteering("first")
	c.pushSteering("second")
	c.setInput("draft")
	c.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})

	if c.activeOverlay() != queueOverlay {
		t.Fatal("queue not open")
	}

	c.steer.Take()
	c.Update(result{answer: "done"})

	if c.activeOverlay() != noOverlay || c.editor.Value() != "draft" {
		t.Fatal("empty queue still owns input")
	}
}

func TestMentionCrossEndpoint(t *testing.T) {
	home := t.TempDir()
	start := func(url, alias string) *agent.Agent {
		s, err := agent.OpenSessionAt(home, home, false)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(s.Close)

		a, err := s.Start(agent.Model{ID: "test", URL: url, NoAuth: true}, alias, nil, "private system text")
		if err != nil {
			t.Fatal(err)
		}

		return a
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"answer"}}]}`))
	}))
	defer srv.Close()

	source := start(srv.URL+"/chat/completions", "source")
	if _, err := source.Turn(t.Context(), "question"); err != nil {
		t.Fatal(err)
	}

	c := testChat(t)

	c.agent = start(srv.URL+"/other/chat/completions", "target")
	for _, key := range []tea.KeyType{tea.KeyEnter, tea.KeyTab} {
		c.setInput("see @@")

		if len(c.menu) != 1 || strings.Contains(ansi.Strip(c.View()), "Share text across endpoints") {
			t.Fatal(c.View())
		}

		c.Update(tea.KeyMsg{Type: key})

		if !strings.Contains(c.editor.Value(), `$TOKI_OUTPUT/`+source.Session().ID()+`.log`) || strings.Contains(c.editor.Value(), "answer") {
			t.Fatal("expected snapshot path only", c.editor.Value())
		}
	}
}

func TestPickerPresentation(t *testing.T) {
	c := testChat(t)
	c.cfg.Default = "main"
	check := func(s string, wants ...string) {
		t.Helper()
		c.setInput(s)

		view := ansi.Strip(c.View())
		for _, want := range wants {
			if !strings.Contains(view, want) {
				t.Fatalf("missing %q: %s", want, view)
			}
		}
	}
	check("/model ", "● ★", "↵ Apply", "Ctrl+R Recap", "←→ Reasoning")
	check("/model nonexistent", "No models found for “nonexistent”", "Backspace Edit filter")
	check("/settings ", "● On", "○ Off")
	check("/settings nonexistent", "No settings found")

	dir := filepath.Join(c.workspace.Root, "review")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: Check changes\n---\nPrivate body"), 0o600); err != nil {
		t.Fatal(err)
	}

	check("/skills rev", "review  Check changes", "↵ Attach")

	if strings.Contains(c.View(), "Private body") {
		t.Fatal(c.View())
	}

	check("/skills nonexistent", "No skills found")
}

func TestResumeListColumns(t *testing.T) {
	c := testChat(t)
	now := time.Now()
	c.sessions = []agent.Summary{{ID: "saved-chat-12345", Title: "First title", Alias: "alpha", Updated: now}, {ID: "saved-chat-67890", Title: "Second title", Alias: "beta", Updated: now}}
	c.setInput("/resume ")

	rows := strings.Split(ansi.Strip(c.View()), "\n")
	for _, row := range rows[2:4] {
		if strings.Contains(row, "#") || strings.Contains(row, "Today") || !strings.HasSuffix(row, now.Format("15:04")+" │") {
			t.Fatal(row)
		}
	}

	if !strings.Contains(rows[2], "❯ First title") || !strings.Contains(rows[2], "alpha") || !strings.Contains(c.View(), "#saved-chat-12345") {
		t.Fatal(c.View())
	}

	c.browser.filter("saved-chat-67890")

	if c.browser.selectedID() != "saved-chat-67890" {
		t.Fatal(c.View())
	}
}

func TestOpenSkillsPanel(t *testing.T) {
	c := testChat(t)
	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }
	open := func() {
		c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/skills")})
		press(tea.KeyEnter)

		if !strings.Contains(c.View(), "Toki · Skills") {
			t.Fatal(c.View())
		}
	}
	open()

	if !strings.Contains(c.View(), "tk skills install") {
		t.Fatal(c.View())
	}

	press(tea.KeyEsc)

	dir := filepath.Join(c.workspace.Root, "review")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("Review the changes"), 0o600); err != nil {
		t.Fatal(err)
	}

	open()

	if !strings.Contains(c.View(), "❯ review") {
		t.Fatal(c.View())
	}

	press(tea.KeyTab)

	if c.editor.Value() != "/skills review" || !c.skillsPanel() || strings.Contains(c.content, "Skill · review") {
		t.Fatal(c.View())
	}

	press(tea.KeyEnter)

	if c.skillsPanel() || !strings.Contains(c.View(), "Skill · review") {
		t.Fatal(c.View())
	}

	_ = c.send("work")
	defer c.cancel()

	open()
	press(tea.KeyEnter)

	if !c.skillsPanel() {
		t.Fatal(c.View())
	}

	press(tea.KeyEsc)

	if c.stopping || c.skillsPanel() {
		t.Fatal(c.View())
	}
}

func TestResumeImportedConversation(t *testing.T) {
	c := testChat(t)
	home := c.workspace.Root
	start := func() *agent.Session {
		t.Helper()

		s, err := agent.OpenSessionAt(home, home, false)
		if err != nil {
			t.Fatal(err)
		}

		return s
	}

	imported := start()
	if err := imported.ImportConversation("test", []agent.ImportedMessage{{Role: "user", Text: "pending question"}}); err != nil {
		t.Fatal(err)
	}

	id := imported.ID()
	imported.Close()

	base := start()

	a, err := base.Start(c.cfg.Models["main"], "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()

	c.agent = a
	for _, key := range []tea.KeyType{tea.KeyEsc, tea.KeyEnter} {
		if err := c.resumeFrom(c.agent.Session(), id, ""); err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(c.View(), "imported chat") || c.agent != a {
			t.Fatal(c.View())
		}

		c.setInput("/model other")
		c.Update(tea.KeyMsg{Type: key})

		if key == tea.KeyEsc && (c.importChatID != "" || c.agent != a) {
			t.Fatal("cancel switched chats")
		}
	}

	s := c.agent.Session()
	defer s.Close()

	if s.ID() != id || s.Alias != "other" || !strings.Contains(c.content, "pending question") {
		t.Fatal(s.ID(), s.Alias, c.content)
	}
}

func TestLoadingPreviewRetriesAfterResume(t *testing.T) {
	c := testChat(t)
	c.sessions = []agent.Summary{{ID: "first"}}
	c.setInput("/resume ")

	cmd := c.key(tea.KeyMsg{Type: tea.KeyCtrlR})
	if cmd == nil || c.browser.preview == nil || !c.browser.preview.loading {
		t.Fatal("preview did not start loading")
	}

	loading := c.browser.preview

	_, retry := c.Update(tea.ResumeMsg{})
	if retry == nil || c.browser.preview == loading || !c.browser.preview.loading {
		t.Fatal("loading preview was not restarted")
	}

	c.Update(recapResult{c.browser.preview, "ready"})

	if c.browser.preview.loading || c.browser.preview.recap != "ready" {
		t.Fatal("preview stayed loading")
	}

	if _, retry := c.Update(tea.ResumeMsg{}); retry != nil {
		t.Fatal("finished preview restarted")
	}
}

func TestPreviewTimeoutClearsPlaceholder(t *testing.T) {
	c := testChat(t)
	c.sessions = []agent.Summary{{ID: "first"}}
	c.setInput("/resume ")

	_ = c.key(tea.KeyMsg{Type: tea.KeyCtrlR})

	panel := c.browser.preview
	if panel == nil || !panel.loading {
		t.Fatal("missing loading preview")
	}

	c.Update(previewTimeout{panel})

	if panel.loading || !strings.Contains(panel.recap, "timed out") {
		t.Fatalf("stuck placeholder: %+v", panel)
	}
}

func TestInputBlockPadding(t *testing.T) {
	c := testChat(t)

	_ = c.send("work")
	defer c.finish()

	c.Update(terminal.ClipboardResult{Image: "fixture"})
	c.appearance.Input.X = new(3)
	c.appearance.Input.Rules = "top"
	c.layout()
	c.setInput("caption")
	rows := strings.Split(ansi.Strip(c.View()), "\n")

	n := slices.Index(rows, strings.Repeat("─", c.width))
	if n < 1 || n+3 >= len(rows) || !strings.HasPrefix(rows[n+1], "   [Image]") || !strings.HasPrefix(rows[n+2], "   ┃ caption") {
		t.Fatal(rows)
	}

	for _, i := range []int{n - 1, n + 1, n + 2, n + 3} {
		if !strings.HasPrefix(rows[i], "   ") || strings.HasPrefix(rows[i], "    ") || ansi.StringWidth(rows[i]) > c.width-3 {
			t.Fatal(rows[i])
		}
	}

	if _, id := c.statusAt(2); id != "" {
		t.Fatal(id)
	}

	if _, id := c.statusAt(3); id != config.WidgetModel {
		t.Fatal(id)
	}
}

func TestTranscriptNoticePadding(t *testing.T) {
	c := testChat(t)
	c.add("Cancelled")
	c.add("Not sent · restored to draft")
	c.add("! Warning\ncontinued")

	if got := ansi.Strip(c.content); got != "  · Cancelled\n\n  · Not sent · restored to draft\n\n  ! Warning\n    continued" {
		t.Fatal(got)
	}

	c.appearance.Reply.X = new(4)
	c.reflow()

	if got := ansi.Strip(c.content); !strings.HasSuffix(got, "    ! Warning\n      continued") {
		t.Fatal(got)
	}
}

func TestMenuGutters(t *testing.T) {
	for _, width := range []int{36, 80} {
		size := screenSize{width: width, height: 12}
		inner, _ := panelSize(width, 11)
		filter := new(choiceList).choiceFrame(size, "", nil)[0]
		body := []string{filter, choiceRow{heading: "Other", count: 2}.title(inner), panelSelection("alpha", false), panelSelection("beta", true)}
		rows := strings.Split(ansi.Strip(panelScreen("Menu", body, "", width, 11)), "\n")

		edge := ""
		if width == 80 {
			edge = "│ "
		}

		for i, want := range []string{"Filter", "Other", "  alpha", "❯ beta"} {
			if !strings.HasPrefix(rows[i+1], edge+want) || ansi.StringWidth(rows[i+1]) > width {
				t.Fatal(rows[i+1])
			}
		}
	}
}

func TestTogglePluginSkill(t *testing.T) {
	c := testChat(t)
	defer func() { _ = c.catalogs.Close() }()

	root := t.TempDir()
	c.workspace = skills.Discover(filepath.Join(root, "skills"), root, root)

	dir := filepath.Join(root, "plugins/team/skills/review")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("Review changes"), 0o600); err != nil {
		t.Fatal(err)
	}

	c.setInput("/skills rev")

	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }

	if !strings.Contains(c.View(), "Ctrl+T Disable") {
		t.Fatal(c.View())
	}

	press(tea.KeyCtrlT)

	if !strings.Contains(c.View(), "[disabled] team:review") || !strings.Contains(c.View(), "Ctrl+T Enable") {
		t.Fatal(c.View())
	}

	press(tea.KeyEnter)

	if !c.skillsPanel() {
		t.Fatal(c.View())
	}

	if text, err := c.workspace.Startup(nil); err != nil || text != "" || c.cfg.Bash.SkillDir != "" {
		t.Fatal(text, err)
	}

	press(tea.KeyCtrlT)

	if text, err := c.workspace.Startup(nil); err != nil || !strings.Contains(text, "review") || c.cfg.Bash.SkillDir == "" {
		t.Fatal(text, err)
	}

	press(tea.KeyEnter)

	if !strings.Contains(c.View(), "Skill · review") {
		t.Fatal(c.View())
	}
}

func TestSkillUsagePanel(t *testing.T) {
	c := testChat(t)
	defer func() { _ = c.catalogs.Close() }()

	root := t.TempDir()

	dir := filepath.Join(root, "skills", "review")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("Review changes"), 0o600); err != nil {
		t.Fatal(err)
	}

	w, err := c.catalogs.Prepare(skills.Discover(filepath.Dir(dir), root, root), "compact")
	if err != nil {
		t.Fatal(err)
	}

	w.Usage = skills.UsageStore{Path: filepath.Join(root, "usage.json"), Chat: "one"}
	if _, err = w.Load([]string{"review", "missing"}); err == nil {
		t.Fatal("accepted invalid batch")
	}

	if _, err = w.Load([]string{"review", "review"}); err != nil {
		t.Fatal(err)
	}

	w.Usage.Chat = "two"
	if _, err = w.Startup([]string{"review"}); err != nil {
		t.Fatal(err)
	}

	c.workspace = w
	c.setInput("/skills rev")

	if !strings.Contains(c.View(), "2 loads · 2 chats · last ") {
		t.Fatal(c.View())
	}
}

func TestChatWordWrapSelection(t *testing.T) {
	c := testChat(t)
	c.view.Width = 14

	const text = "Привет друзья"

	c.message(inputPrompt, text)
	c.message("", text)

	if got := ansi.Strip(c.content); got != "┃ Привет\n┃ друзья\n\n  Привет\n  друзья" {
		t.Fatalf("wrapped transcript: %q", got)
	}

	for _, y := range []int{1, 4} {
		s := selection{screen: c.content, start: tea.MouseMsg{X: 2, Y: y}, end: tea.MouseMsg{X: 7, Y: y}}
		if got := s.text(); got != "друзья" {
			t.Fatalf("selection on row %d: %q", y, got)
		}
	}

	c.view.Width = 40
	c.reflow()

	if strings.Count(ansi.Strip(c.content), text) != 2 {
		t.Fatal(c.content)
	}
}

func TestRussianDraftWrapCursor(t *testing.T) {
	c := testChat(t)

	const text = "Проверить изменения перед отправкой"

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
	c.Update(tea.KeyMsg{Type: tea.KeyLeft})
	c.Update(tea.WindowSizeMsg{Width: 32, Height: 20})

	if view := ansi.Strip(c.editorView()); !strings.Contains(view, "отправкой") || c.editor.LineInfo().RowOffset != 1 {
		t.Fatalf("draft: %q", view)
	}

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!")})

	if got := c.editor.Value(); got != "Проверить изменения перед отправко!й" {
		t.Fatalf("edited draft: %q", got)
	}
}
