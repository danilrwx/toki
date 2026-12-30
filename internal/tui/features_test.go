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
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/terminal"
)

func TestScrollDuringWork(t *testing.T) {
	c := testChat(t)
	c.message("", strings.Repeat("older\n", 70)+"last line")

	_ = c.send("work")
	defer c.cancel()

	c.Update(tea.WindowSizeMsg{Width: 70, Height: 16})

	if !c.view.AtBottom() {
		t.Fatal("not following")
	}

	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})

	offset := c.view.YOffset
	if c.view.AtBottom() {
		t.Fatal("wheel did not scroll")
	}

	c.Update(agent.ToolEvent{Name: "bash", Command: "cat main.go"})

	if c.view.YOffset != offset {
		t.Fatal("jumped during tool call")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlEnd})

	if !c.view.AtBottom() {
		t.Fatal("did not jump back")
	}

	c.setInput("wait")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	for _, height := range []int{20, 12, 8, 7, 6, 5} {
		c.Update(tea.WindowSizeMsg{Width: 70, Height: height})

		v := ansi.Strip(c.View())
		if !strings.Contains(v, "… (") || !strings.Contains(v, "model-primary · default") || !strings.HasSuffix(strings.TrimSpace(v), "—") || lipgloss.Height(v) != height {
			t.Fatalf("height=%d: %s", height, v)
		}
	}
}

func TestMentionNavigation(t *testing.T) {
	c := testChat(t)
	c.files = []choice{{value: "a.go"}, {value: "b.go"}, {value: "c.go"}}
	c.setInput("Review @go")

	for _, step := range []struct {
		key  tea.KeyType
		want int
	}{{tea.KeyCtrlP, 2}, {tea.KeyCtrlN, 0}, {tea.KeyCtrlN, 1}} {
		c.key(tea.KeyMsg{Type: step.key})

		if c.selected != step.want || c.editor.Value() != "Review @go" {
			t.Fatal(c.View())
		}
	}

	c.key(tea.KeyMsg{Type: tea.KeyTab})

	if c.editor.Value() != "Review @b.go " {
		t.Fatal(c.View())
	}

	c.setInput("Review @missing")
	c.key(tea.KeyMsg{Type: tea.KeyCtrlP})

	if c.editor.Value() != "Review @missing" {
		t.Fatal(c.View())
	}
}

func TestPickFilesAndPaste(t *testing.T) {
	t.Chdir(t.TempDir())

	if err := os.WriteFile("тест name.go", []byte("not for the model"), 0o600); err != nil {
		t.Fatal(err)
	}

	c := testChat(t)
	c.setInput("Review @тн")

	if len(c.menu) != 0 {
		t.Fatal("unexpected match")
	}

	c.setInput("Review @тnmgo")
	c.key(tea.KeyMsg{Type: tea.KeyTab})

	if c.editor.Value() != `Review @"тест name.go" ` {
		t.Fatal(c.editor.Value())
	}

	raw := strings.Repeat("строка\n", 200)
	c.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(raw), Paste: true})

	if !strings.Contains(c.editor.Value(), "[Pasted text #1, 200 lines]") {
		t.Fatal(c.editor.Value())
	}

	_ = c.key(tea.KeyMsg{Type: tea.KeyEnter})
	defer c.cancel()

	if len(c.history) != 1 || c.history[0].Text != `Review @"тест name.go" `+raw || strings.Contains(c.View(), "строка") {
		t.Fatal("wrong paste expansion")
	}
}

func TestEffortAndRender(t *testing.T) {
	c := testChat(t)
	c.setInput("/effort hg")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.currentEffort() != "high" {
		t.Fatal(c.View())
	}

	c.setInput("/effort default")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if c.currentEffort() != "default" {
		t.Fatal(c.View())
	}

	md := "## Heading\n- **bold**\n| key | value |\n| --- | --- |\n| α | 42 |\n```go\nfunc test() {}\n```"

	v := ansi.Strip(terminal.Markdown(md, 50))
	if !strings.Contains(v, "• bold") || !strings.Contains(v, "│ 42") || !strings.Contains(v, "func test() {}") {
		t.Fatal(v)
	}

	if got := terminal.BashSummary([]string{`$ "cat main.go"`, `$ "go test ./..."`, `$ "echo secret > file"`}); got != " · cat main.go · go test" {
		t.Fatal(got)
	}
}

func TestSavedPrompts(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)

	s, err := agent.OpenSessionAt(home, ".", false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	c := testChat(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":80}}}`))
	}))
	defer server.Close()

	t.Setenv("TEST_KEY", "fake")

	model := agent.Model{ID: "test", KeyEnv: "TEST_KEY", URL: server.URL}
	c.cfg.Models["main"] = model

	a, err := s.Start(model, "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	c.agent = a
	if err := c.branch(true); err == nil {
		t.Fatal("forked empty session")
	}

	for _, q := range []string{"first", "second"} {
		if _, err := a.Turn(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}

	if report := terminal.UsageReport(s.Total, a.Usage()); !strings.Contains(report, "without cache read 60") {
		t.Fatal(report)
	}

	if err := c.branch(false); err != nil {
		t.Fatal(err)
	}

	defer func() { c.agent.Session().Close() }()

	c.key(tea.KeyMsg{Type: tea.KeyUp})

	if c.editor.Value() != "second" {
		t.Fatal(c.editor.Value())
	}

	c.setInput("/resume frst")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})

	if v := c.View(); !strings.Contains(v, "first") || !strings.Contains(v, "second") || c.agent.Session().Total.Requests != 2 {
		t.Fatal(v)
	}
}

func TestMarkdownAnswers(t *testing.T) {
	text := "## Summary\n\n- **Fixed** `foo.go`\n- *Tests* [details](https://example.test)\n\n```go\nfmt.Println(\"**literal**\")\n```\n\n> checked"
	c := testChat(t)
	c.message("", text)

	view := ansi.Strip(c.View())
	for _, want := range []string{"Summary", "• Fixed foo.go", "Tests details", "**literal**", "│ checked"} {
		if !strings.Contains(view, want) {
			t.Fatal(view)
		}
	}

	if strings.ContainsAny(view, "`#") || strings.Contains(view, "**Fixed**") || c.thread[0].text != text {
		t.Fatal(view)
	}

	if strings.Contains(terminal.Markdown("&#27;[31m", 40), "\x1b[31m") {
		t.Fatal("decoded terminal escape")
	}
}

func TestIdleCacheNotification(t *testing.T) {
	c := testChat(t)
	now := time.Now()

	c.agent.Session().Cache = agent.CacheSample{At: now, Input: 5000, Read: 4500}
	if c.cacheIdle(now.Add(299*time.Second)) || !c.cacheIdle(now.Add(5*time.Minute)) {
		t.Fatal("wrong threshold")
	}

	c.agent.Session().Cache.At = now.Add(-6 * time.Minute)
	c.Update(idleCheck(now))

	if len(c.thread) != 0 || !strings.Contains(ansi.Strip(c.status()), "90% cached · idle") {
		t.Fatal(c.View())
	}

	path := "config.yaml"

	t.Chdir(t.TempDir())

	if err := os.WriteFile(path, []byte("models:\n  main: {id: test, cache_warn_after: 0s}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := (config.Paths{}).Read(path)
	if err != nil {
		t.Fatal(err)
	}

	c.cfg = cfg
	c.agent = agent.New(cfg.Models["main"], nil, "")

	c.agent.Session().Cache = agent.CacheSample{At: now.Add(-6 * time.Minute), Input: 5000, Read: 4500}
	if c.cacheIdle(now.Add(time.Hour)) || strings.Contains(c.status(), "idle") {
		t.Fatal("disabled")
	}
}

func TestResumeScrolling(t *testing.T) {
	c := testChat(t)
	if err := json.Unmarshal([]byte(`{"messages":[{"role":"user","content":"first"},{"role":"assistant","content":"`+strings.Repeat(`long answer\n`, 60)+`last"}]}`), c.agent.Session()); err != nil {
		t.Fatal(err)
	}

	c.showHistory()

	size := tea.WindowSizeMsg{Width: 65, Height: 12}

	_, cmd := c.Update(size)
	if cmd == nil || cmd() != tea.EnableMouseCellMotion() || !c.view.AtBottom() || !strings.Contains(c.View(), "last") {
		t.Fatal(c.View())
	}

	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})

	offset := c.view.YOffset
	if c.view.AtBottom() {
		t.Fatal("wheel ignored after resume")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyPgUp})

	if c.view.YOffset >= offset {
		t.Fatal("page up ignored")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlHome})

	if !strings.Contains(c.View(), "first") {
		t.Fatal(c.View())
	}

	c.execute("/mouse")

	if _, cmd = c.Update(size); cmd != nil || c.view.MouseWheelEnabled {
		t.Fatal("overrode native selection")
	}
}

func TestDragSelection(t *testing.T) {
	s := selection{screen: "xx\x1b[32mтест\x1b[0m  \nabc", start: tea.MouseMsg{X: 1, Y: 1}, end: tea.MouseMsg{X: 2}}

	screen, text := s.highlight(), s.text()
	if text != "тест\nab" || ansi.Strip(screen) != ansi.Strip(s.screen) {
		t.Fatalf("%q %q", screen, text)
	}

	c := testChat(t)
	c.view.MouseWheelEnabled = true
	m := tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
	c.Update(m)
	c.drag.screen = "abc"
	m.Action, m.X = tea.MouseActionMotion, 1
	c.Update(m)

	if !strings.Contains(c.View(), "\x1b[7mab") {
		t.Fatal(c.View())
	}

	m.Action = tea.MouseActionRelease
	if _, cmd := c.Update(m); cmd == nil || c.drag != nil {
		t.Fatal("missing copy command")
	}
}

func TestClickKeepsFrame(t *testing.T) {
	c := testChat(t)
	c.message("", strings.Repeat("older\n", 70)+"last line")
	c.Update(tea.WindowSizeMsg{Width: 70, Height: 16})
	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})

	before := c.View()
	for _, action := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
		c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: action, X: 3, Y: 2})

		if c.View() != before {
			t.Fatalf("frame changed on %v", action)
		}
	}
}

func TestCopyOnMouseRelease(t *testing.T) {
	for _, button := range []tea.MouseButton{tea.MouseButtonLeft, tea.MouseButtonNone} {
		c := testChat(t)
		c.view.MouseWheelEnabled = true

		var copied string

		c.copyText = func(text string) error { copied = text; return nil }

		_, cmd := c.Update(tea.MouseMsg{Button: tea.MouseButtonNone, Action: tea.MouseActionRelease, X: 3})
		if cmd != nil || c.drag != nil {
			t.Fatal("release without press selected text")
		}

		c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		c.drag.screen = "abc\ndef"

		_, cmd = c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion, X: 1, Y: 1})
		if cmd != nil || copied != "" {
			t.Fatal("copied before release")
		}

		_, cmd = c.Update(tea.MouseMsg{Button: button, Action: tea.MouseActionRelease, X: 1, Y: 1})
		if cmd == nil || c.drag != nil {
			t.Fatal(button, "selection did not finish")
		}

		if msg := cmd(); msg != nil || copied != "abc\nde" {
			t.Fatalf("button %v: got %q (%v)", button, copied, msg)
		}
	}
}

func TestCopyFallsBackToOSC52(t *testing.T) {
	c := testChat(t)
	c.view.MouseWheelEnabled = true

	var terminal bytes.Buffer

	c.terminal = &terminal
	c.copyText = func(string) error { return os.ErrNotExist }
	c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	c.drag.screen = "abc"

	_, cmd := c.Update(tea.MouseMsg{Button: tea.MouseButtonNone, Action: tea.MouseActionRelease, X: 2})
	if cmd == nil || cmd() != nil || terminal.String() != ansi.SetSystemClipboard("abc") {
		t.Fatal("missing clipboard fallback")
	}
}

func TestReplyButtonsAfterScrollAndResize(t *testing.T) {
	c := testChat(t)
	c.view.MouseWheelEnabled = true

	var copied string

	c.copyText = func(text string) error { copied = text; return nil }
	c.message("", strings.Repeat("older paragraph\n\n", 25)+"```go\nfirst()\n```\n\n```go\n\tsecond() // "+strings.Repeat("wide", 20)+"\n```")
	c.Update(tea.WindowSizeMsg{Width: 46, Height: 16})

	click := func(x, y int) tea.Cmd {
		t.Helper()
		c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: x, Y: y})
		_, cmd := c.Update(tea.MouseMsg{Button: tea.MouseButtonNone, Action: tea.MouseActionRelease, X: x, Y: y})

		return cmd
	}

	var second terminal.Button

	for _, b := range c.buttons {
		if strings.Contains(b.Text, "second()") {
			second = b
		}
	}

	if second.Text == "" {
		t.Fatal("missing code button")
	}

	c.view.SetYOffset(second.Row - min(1, second.Row))
	row := second.Row - c.view.YOffset

	rows := strings.Split(ansi.Strip(c.View()), "\n")
	if row < 0 || row >= c.visibleRows() || !strings.Contains(rows[row], "Copy") {
		t.Fatal(c.View())
	}

	if cmd := click(second.Start+2, row); cmd == nil {
		t.Fatal("missed button")
	} else {
		c.Update(cmd())
	}

	if copied != "\tsecond() // "+strings.Repeat("wide", 20)+"\n" {
		t.Fatalf("copied rendered code: %q", copied)
	}
}

func TestRightDragQuotesWithoutCopying(t *testing.T) {
	for _, button := range []tea.MouseButton{tea.MouseButtonRight, tea.MouseButtonNone} {
		c := testChat(t)
		c.view.MouseWheelEnabled = true
		c.message("", "alpha\n\nbeta")
		c.setInput("draft")
		c.copyText = func(string) error { t.Fatal("right drag touched clipboard"); return nil }
		mouse := func(action tea.MouseAction, b tea.MouseButton, x, y int) tea.Cmd {
			_, cmd := c.Update(tea.MouseMsg{Button: b, Action: action, X: x, Y: y})
			return cmd
		}
		mouse(tea.MouseActionPress, tea.MouseButtonRight, 2, 0)

		if cmd := mouse(tea.MouseActionRelease, button, 2, 0); cmd != nil || c.editor.Value() != "draft" {
			t.Fatal("right click changed draft")
		}

		mouse(tea.MouseActionPress, tea.MouseButtonRight, 2, 0)
		mouse(tea.MouseActionMotion, tea.MouseButtonRight, 5, 2)

		if c.editor.Value() != "draft" {
			t.Fatal("quoted before release")
		}

		if cmd := mouse(tea.MouseActionRelease, button, 5, 2); cmd != nil || c.cancel != nil || c.drag != nil {
			t.Fatal("quote started a command or left selection active")
		}

		if got := c.editor.Value(); got != "draft\n\n> alpha\n> \n> beta\n\n" {
			t.Fatalf("unexpected quote: %q", got)
		}
	}
}

func TestDragAcrossScrollback(t *testing.T) {
	for _, button := range []tea.MouseButton{tea.MouseButtonLeft, tea.MouseButtonRight} {
		c := testChat(t)
		c.view.MouseWheelEnabled = true

		content := make([]string, 40)
		for i := range content {
			content[i] = fmt.Sprintf("line%02d", i)
		}

		c.message("stats", strings.Join(content, "\n"))

		var copied string

		c.copyText = func(text string) error { copied = text; return nil }
		mouse := func(action tea.MouseAction, b tea.MouseButton, x, y int) tea.Cmd {
			_, cmd := c.Update(tea.MouseMsg{Button: b, Action: action, X: x, Y: y})
			return cmd
		}

		c.view.GotoBottom()
		mouse(tea.MouseActionPress, button, 7, c.visibleRows()-1)
		mouse(tea.MouseActionMotion, button, 2, 0)

		for range 20 {
			mouse(tea.MouseActionPress, tea.MouseButtonWheelUp, 2, 0)
		}

		if c.drag == nil || c.view.YOffset != 0 || !strings.Contains(c.View(), "\x1b[7mline00") || copied != "" {
			t.Fatal("wheel lost selection or copied early", c.View())
		}

		mouse(tea.MouseActionPress, tea.MouseButtonWheelDown, 2, 0)

		if c.drag == nil || c.view.YOffset == 0 {
			t.Fatal("could not scroll back during selection")
		}

		mouse(tea.MouseActionPress, tea.MouseButtonWheelUp, 2, 0)
		c.message("stats", "new output")

		cmd := mouse(tea.MouseActionRelease, tea.MouseButtonNone, 2, 0)

		if c.drag != nil {
			t.Fatal("selection left active")
		}

		want := strings.Join(content, "\n  ")
		if button == tea.MouseButtonLeft {
			if cmd == nil {
				t.Fatal("release did not copy")
			}

			c.Update(cmd())

			if copied != want {
				t.Fatalf("copied %q", copied)
			}
		} else if cmd != nil || copied != "" || c.editor.Value() != "> "+strings.ReplaceAll(want, "\n", "\n> ")+"\n\n" {
			t.Fatal("did not quote across scrollback", c.editor.Value())
		}
	}
}

func TestScrollFrameHasNoTerminalTabs(t *testing.T) {
	c := testChat(t)
	c.view.MouseWheelEnabled = true
	c.Update(tea.WindowSizeMsg{Width: 46, Height: 16})
	c.message("", "```go\n"+strings.Repeat("\treturn somethingWideAndWrapped()\n", 30)+"```")
	c.setInput("draft")
	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})

	check := func() {
		t.Helper()

		screen := ansi.Strip(c.View())

		rows := strings.Split(screen, "\n")
		if len(rows) != c.height || strings.ContainsRune(screen, '\t') {
			t.Fatal("unstable terminal rows", len(rows))
		}

		for _, row := range rows {
			if ansi.StringWidth(row) > c.width {
				t.Fatal("line wider than terminal")
			}
		}

		if !strings.HasPrefix(rows[len(rows)-2], "┃ draft") {
			t.Fatal("prompt moved", screen)
		}
	}
	check()
	c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 2, Y: 2})
	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress, X: 2, Y: 1})
	check()
}

func TestDoubleClickCopiesTrimmedLine(t *testing.T) {
	c := testChat(t)
	c.view.MouseWheelEnabled = true
	c.message("stats", "  one  two  \n  other line  ")

	var copied string

	c.copyText = func(text string) error { copied = text; return nil }

	click := func(x, y int) tea.Cmd {
		c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: x, Y: y})
		_, cmd := c.Update(tea.MouseMsg{Button: tea.MouseButtonNone, Action: tea.MouseActionRelease, X: x, Y: y})

		return cmd
	}
	if cmd := click(5, 0); cmd != nil {
		t.Fatal("single click copied")
	}

	c.lineClick.at = time.Now().Add(-doubleClickInterval - time.Second)

	if cmd := click(5, 0); cmd != nil {
		t.Fatal("slow second click copied")
	}

	if cmd := click(5, 1); cmd != nil {
		t.Fatal("different line copied")
	}

	if cmd := click(5, 0); cmd != nil {
		t.Fatal("different line copied")
	}

	if cmd := click(6, 0); cmd == nil {
		t.Fatal("double click missed")
	} else {
		batch := cmd().(tea.BatchMsg)
		c.Update(batch[0]())

		if !strings.Contains(c.View(), "\x1b[7m    one  two") {
			t.Fatal("copied line did not flash", c.View())
		}

		c.Update(batch[1]())

		if c.flash != nil || strings.Contains(c.View(), "\x1b[7m    one  two") {
			t.Fatal("flash did not expire")
		}
	}

	if copied != "one  two" {
		t.Fatalf("unexpected clipboard: %q", copied)
	}

	if c.drag != nil || c.lineClick != (lineClick{}) {
		t.Fatal("click state not cleared")
	}
}

func TestDoubleRightClickQuotesAndFlashes(t *testing.T) {
	c := testChat(t)
	c.view.MouseWheelEnabled = true
	c.message("stats", "  quote me  ")
	c.copyText = func(string) error { t.Fatal("quote touched clipboard"); return nil }
	c.setInput("draft")

	click := func() tea.Cmd {
		c.Update(tea.MouseMsg{Button: tea.MouseButtonRight, Action: tea.MouseActionPress, X: 5, Y: 0})
		_, cmd := c.Update(tea.MouseMsg{Button: tea.MouseButtonNone, Action: tea.MouseActionRelease, X: 5, Y: 0})

		return cmd
	}
	if cmd := click(); cmd != nil || c.editor.Value() != "draft" {
		t.Fatal("single click changed draft")
	}

	done := click()
	if done == nil || c.editor.Value() != "draft\n\n> quote me\n\n" || !strings.Contains(c.View(), "\x1b[7m    quote me") {
		t.Fatal(c.View())
	}

	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})

	if c.flash != nil || c.editor.Value() != "draft\n\n> quote me\n\n" {
		t.Fatal(c.View())
	}

	c.Update(done())
}

func TestReasoningCommandAlias(t *testing.T) {
	c := testChat(t)
	enter := tea.KeyMsg{Type: tea.KeyEnter}

	c.setInput("/reas")
	c.key(enter)

	if c.editor.Value() != "/reasoning " || c.menu[c.selected].value != "/reasoning default" {
		t.Fatal(c.View())
	}

	c.setInput("/reasoning lo")
	c.key(enter)

	if c.currentEffort() != "low" || c.configuredEffort() != "default" {
		t.Fatal("expected low in this chat only", c.View())
	}

	c.setInput("/reasoning ")

	if got := c.menu[c.selected].value; got != "/reasoning low" {
		t.Fatal("picker did not select the current effort:", got)
	}
}

func TestHomeMention(t *testing.T) {
	home := t.TempDir()
	t.Chdir(t.TempDir())

	dir := filepath.Join(home, "my docs")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "тест.md"), []byte("not attached"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile("local.go", nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, prefix := range []string{"@~/", "@ ~/"} {
		c := testChat(t)
		c.cfg.Paths.Home = home
		c.setInput("Read @local")
		c.setInput("Read " + prefix + "my")

		if len(c.menu) != 1 || c.menu[0].value != "~/my docs/" {
			t.Fatal(c.menu)
		}

		c.key(tea.KeyMsg{Type: tea.KeyTab})

		if len(c.menu) != 1 || c.menu[0].value != "~/my docs/тест.md" {
			t.Fatal(c.editor.Value(), c.menu)
		}

		c.key(tea.KeyMsg{Type: tea.KeyEnter})

		if c.editor.Value() != `Read @"~/my docs/тест.md" ` || c.cancel != nil {
			t.Fatal(c.editor.Value())
		}

		c.setInput("Read @local")

		if len(c.menu) != 1 || c.menu[0].value != "local.go" {
			t.Fatal(c.menu)
		}
	}
}

func TestTabCompletesModelWithoutSwitching(t *testing.T) {
	c := testChat(t)
	before := c.agent.Session().Alias
	c.setInput("/model ")

	if len(c.menu) == 0 {
		t.Fatal("no models")
	}

	want := c.menu[c.selected].value
	c.key(tea.KeyMsg{Type: tea.KeyTab})

	if c.editor.Value() != want || c.agent.Session().Alias != before {
		t.Fatalf("Tab changed model or failed to complete: %q, %q", c.editor.Value(), c.agent.Session().Alias)
	}
}

func TestTabCompletesEverySlashCommandWithoutExecuting(t *testing.T) {
	for _, item := range commands {
		t.Run(strings.TrimPrefix(item.value, "/"), func(t *testing.T) {
			c := testChat(t)

			c.setInput("/")

			found := false

			for i, candidate := range c.menu {
				if candidate.value == item.value {
					c.selected = i
					found = true

					break
				}
			}

			if !found {
				t.Fatalf("missing command %q", item.value)
			}

			cmd := c.key(tea.KeyMsg{Type: tea.KeyTab})

			if got := c.editor.Value(); got != item.value+" " {
				t.Fatalf("got %q", got)
			}

			if cmd != nil || len(c.commandUsage) != 0 || c.agent.Session().Alias != "main" || c.cancel != nil || c.quitAfterTurn {
				t.Fatalf("Tab executed %s", item.value)
			}

			cmd = c.key(tea.KeyMsg{Type: tea.KeyTab})

			if cmd != nil || len(c.commandUsage) != 0 || c.agent.Session().Alias != "main" || c.cancel != nil || c.quitAfterTurn {
				t.Fatalf("second Tab executed %s", item.value)
			}
		})
	}
}

func TestTabCompletesSlashArgumentsWithoutExecuting(t *testing.T) {
	for _, prefix := range []string{"/model ", "/models ", "/reasoning ", "/effort ", "/status ", "/context ", "/export ", "/settings ", "/settings model ", "/settings effort ", "/login ", "/logout ", "/mcp ", "/skills "} {
		t.Run(strings.TrimSpace(prefix), func(t *testing.T) {
			c := testChat(t)
			c.cfg.Providers = map[string]config.Provider{"test": {Auth: "bearer"}}
			c.cfg.Servers = mcp.Servers{"test": {URL: "https://example.test"}}

			dir := filepath.Join(c.workspace.Root, "review")

			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("Review changes"), 0o600); err != nil {
				t.Fatal(err)
			}

			c.setInput(prefix)

			if len(c.menu) == 0 {
				t.Fatal("no choices")
			}

			want := c.menu[c.selected].value

			cmd := c.key(tea.KeyMsg{Type: tea.KeyTab})

			if got := strings.TrimSpace(c.editor.Value()); got != strings.TrimSpace(want) {
				t.Fatalf("got %q, want %q", got, want)
			}

			if cmd != nil || len(c.commandUsage) != 0 || c.agent.Session().Alias != "main" || c.cancel != nil {
				t.Fatalf("Tab executed %s", prefix)
			}
		})
	}
}

func TestTabCompletesSkillOnSmallScreen(t *testing.T) {
	c := testChat(t)

	dir := filepath.Join(c.workspace.Root, "review")

	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("Review changes"), 0o600); err != nil {
		t.Fatal(err)
	}

	c.Update(tea.WindowSizeMsg{Width: 30, Height: 7})

	c.setInput("/skills rev")

	if len(c.menu) != 1 {
		t.Fatal(c.menu)
	}

	c.key(tea.KeyMsg{Type: tea.KeyTab})

	if c.editor.Value() != "/skills review" || len(c.commandUsage) != 0 {
		t.Fatal(c.editor.Value())
	}
}

func TestDragCopiesLogicalLines(t *testing.T) {
	for _, prefix := range []string{"", inputPrompt} {
		c := testChat(t)
		c.view.Width = 14

		const text = "Привет друзья\nЭто длинноесловобезпробелов\n\nЕщё абзац"
		c.message(prefix, text)
		c.reflow() // Exercise the cached reply as well.

		var copied string

		c.copyText = func(value string) error { copied = value; return nil }
		c.selectText(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 0, Y: 0})

		cmd := c.selectText(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease, X: 13, Y: c.visibleRows() - 1})
		if cmd == nil {
			t.Fatal("no copy command")
		}

		cmd()

		if copied != text {
			t.Fatalf("prefix %q: copied %q, want %q; rendered %q", prefix, copied, text, ansi.Strip(c.content))
		}
	}
}

func TestDragWrappedPartialScrollback(t *testing.T) {
	c := testChat(t)
	c.view.Width = 14
	c.view.Height = 2
	c.message("", "first\n\nПривет друзья")
	c.view.GotoBottom()

	for _, scroll := range []bool{false, true} {
		c.selectText(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 5, Y: 1})

		end := tea.MouseMsg{X: 4, Y: 0}
		if scroll {
			c.moveSelection(end, -1)
			c.moveSelection(end, 1)
		} else {
			c.drag.track(end)
		}

		if got := c.drag.text(); got != "ивет друз" {
			t.Fatalf("scroll %v: got %q", scroll, got)
		}

		c.drag = nil
	}
}

func TestDragKeepsSpacesAtSoftWrap(t *testing.T) {
	const text = "Hello  everyone"

	for _, prefix := range []string{"", inputPrompt} {
		c := testChat(t)
		c.message(prefix, text)

		for _, width := range []int{14, 40} {
			c.view.Width = width
			c.reflow()

			for _, button := range []tea.MouseButton{tea.MouseButtonLeft, tea.MouseButtonRight} {
				c.setInput("")

				var copied string

				c.copyText = func(value string) error { copied = value; return nil }
				c.selectText(tea.MouseMsg{Button: button, Action: tea.MouseActionPress})

				cmd := c.selectText(tea.MouseMsg{Button: button, Action: tea.MouseActionRelease, X: width - 1, Y: c.visibleRows() - 1})
				if button == tea.MouseButtonRight {
					if got := c.editor.Value(); got != "> "+text+"\n\n" {
						t.Errorf("width %d quoted %q", width, got)
					}
				} else {
					if cmd == nil {
						t.Fatal("no copy command")
					}

					cmd()

					if copied != text {
						t.Errorf("width %d copied %q", width, copied)
					}
				}
			}
		}
	}
}

func TestDragAutoScroll(t *testing.T) {
	for _, up := range []bool{false, true} {
		c := testChat(t)
		c.view.MouseWheelEnabled = true

		lines := make([]string, 60)
		for i := range lines {
			lines[i] = fmt.Sprintf("line%02d", i)
		}

		c.message("stats", strings.Join(lines, "\n"))
		c.view.GotoTop()

		start := tea.MouseMsg{Button: tea.MouseButtonLeft, X: 2, Y: 0}

		end := tea.MouseMsg{Button: tea.MouseButtonLeft, X: 7, Y: c.height - 1}
		if up {
			c.view.GotoBottom()

			start, end = end, start
			start.Y = c.visibleRows() - 1
		}

		var copied string

		c.copyText = func(text string) error { copied = text; return nil }
		start.Action = tea.MouseActionPress
		c.Update(start)

		end.Action = tea.MouseActionMotion

		_, cmd := c.Update(end)
		if cmd == nil || c.drag.auto == nil {
			t.Fatal("edge did not start scrolling")
		}

		tick := c.drag.auto
		for i := 0; cmd != nil && i < len(lines); i++ {
			_, cmd = c.Update(tick)
		}

		if cmd != nil || c.drag.auto != nil || copied != "" || up && !c.view.AtTop() || !up && !c.view.AtBottom() {
			t.Fatal("scroll did not stop at transcript boundary", c.view.YOffset)
		}

		c.message("stats", "output during drag")

		end.Action = tea.MouseActionRelease
		end.Button = tea.MouseButtonNone

		_, cmd = c.Update(end)
		if cmd == nil {
			t.Fatal("release did not copy")
		}

		cmd()

		if copied != strings.Join(lines, "\n  ") {
			t.Fatalf("copied %q", copied)
		}
	}
}

func TestDragAutoScrollStops(t *testing.T) {
	c := testChat(t)
	c.view.MouseWheelEnabled = true
	c.message("stats", strings.Repeat("text\n", 60))
	c.view.GotoTop()
	edge := c.visibleRows() - 1
	mouse := func(action tea.MouseAction, y int) tea.Cmd {
		_, cmd := c.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: action, X: 3, Y: y})
		return cmd
	}
	mouse(tea.MouseActionPress, edge)
	mouse(tea.MouseActionMotion, edge+1)

	first := c.drag.auto
	if first == nil || mouse(tea.MouseActionMotion, edge+2) != nil {
		t.Fatal("expected a single timer")
	}

	c.Update(first)

	offset := c.view.YOffset
	if offset == 0 {
		t.Fatal("did not advance")
	}

	mouse(tea.MouseActionMotion, 2)
	c.Update(first)

	if c.view.YOffset != offset {
		t.Fatal("scrolled inside transcript")
	}

	mouse(tea.MouseActionMotion, edge)

	next := c.drag.auto
	if next == nil || next == first {
		t.Fatal("timer not restarted")
	}

	mouse(tea.MouseActionRelease, edge)
	mouse(tea.MouseActionPress, 0)
	mouse(tea.MouseActionMotion, edge)
	c.Update(next)

	if c.view.YOffset != offset {
		t.Fatal("stale tick moved new selection")
	}

	c.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})

	if c.drag.auto != nil {
		t.Fatal("wheel did not stop timer")
	}
}
