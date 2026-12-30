// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/config"
)

func TestRecapModelShortcut(t *testing.T) {
	c := testChat(t)
	c.setInput("/model remote")

	press := func() { c.Update(tea.KeyMsg{Type: tea.KeyCtrlR}) }
	press()

	if c.cfg.Recap.Enabled || c.confirmRecapModel != "remote" {
		t.Fatal(c.View())
	}

	press()

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !saved.Recap.Enabled || saved.Recap.Model != "remote" || !saved.Recap.AllowOtherConnection || c.agent.Session().Alias != "main" || c.cfg.Default != "" || !strings.Contains(c.modelMarks("remote"), "Recap") {
		t.Fatal(err, c.View())
	}
}

func TestRecapChoiceChange(t *testing.T) {
	c := testChat(t)
	c.setInput("/model ")
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
	c.Update(tea.KeyMsg{Type: tea.KeyDown})

	if c.confirmRecapModel != "" || c.cfg.Recap.Enabled {
		t.Fatal("confirmation survived navigation")
	}
}

func TestManualRecap(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 4:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":"unsupported_parameter","message":"PRIVATE"}}`)

			return
		case 5:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"PRIVATE"},"finish_reason":"length"}],"usage":{"prompt_tokens":10,"completion_tokens":150}}`)
			return
		}

		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Short summary"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	home := t.TempDir()

	s, err := agent.OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	m := agent.Model{ID: "test", URL: server.URL, NoAuth: true}

	a, err := s.Start(m, "main", nil, "")
	if err != nil {
		t.Fatal(err)
	}

	c := testChat(t)
	c.open(a)
	c.cfg.Models["main"] = m
	c.cfg.Recap = agent.RecapSettings{Enabled: true, Model: "main"}
	c.execute("/recap")

	if c.recapJob != nil {
		t.Fatal("empty chat")
	}

	if _, err := a.Turn(t.Context(), "Hi"); err != nil {
		t.Fatal(err)
	}

	if c.startRecap(false) != nil {
		t.Fatal("automatic request too early")
	}

	for range 2 {
		cmd := c.execute("/recap")

		job := c.recapJob
		if cmd == nil || job == nil {
			t.Fatal("missing recap")
		}

		c.execute("/recap")

		if c.recapJob != job {
			t.Fatal("duplicate request")
		}

		c.Update(cmd())
	}

	if calls.Load() != 3 || strings.Count(c.content, "Short summary") != 2 {
		t.Fatal(calls.Load(), c.content)
	}

	for _, want := range []string{"unsupported_parameter", "output token limit reached"} {
		cmd := c.execute("/recap")
		c.Update(cmd())

		if !strings.Contains(c.content, want) || strings.Contains(c.content, "PRIVATE") {
			t.Fatal(c.content)
		}
	}

	if text, _ := s.SavedRecap(); text != "Short summary" || s.Total.Output != 150 {
		t.Fatal(text, s.Total)
	}
}

func TestResumeSavedRecap(t *testing.T) {
	c := testChat(t)
	c.sessions = []agent.Summary{{ID: "first", Title: "First"}, {ID: "second", Title: "Old", RecapText: "Updated widgets", SuggestedTitle: "Widget layout"}}
	c.setInput("/resume ")
	c.browser.filter("widgets")

	if c.browser.selectedID() != "second" || !strings.Contains(c.browser.resumeView(), "Updated widgets") {
		t.Fatal(c.browser.resumeView())
	}

	c.key(tea.KeyMsg{Type: tea.KeyCtrlT})

	if c.browser.renameText != "Old" {
		t.Fatal(c.browser.renameText)
	}

	c.key(tea.KeyMsg{Type: tea.KeyCtrlU})

	if c.browser.renameText != "" {
		t.Fatal(c.browser.renameText)
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.sessions[1].Title != "Old" || c.browser.selectedID() != "second" {
		t.Fatal(c.sessions)
	}
}

func TestRecapOriginalTitleSearch(t *testing.T) {
	list := []agent.Summary{{ID: "chat", Title: "Updated menus", OriginalTitle: "previous question"}}
	for _, tree := range []bool{false, true} {
		choices := sessionChoices(list, "previous", tree, false)
		if len(choices) != 1 || !strings.Contains(choices[0].detail, "Updated menus") {
			t.Fatal(choices)
		}
	}
}

func TestSessionTitleFlow(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		switch calls.Add(1) {
		case 1:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}]}`)
		default:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Title: Automatic title\nShort summary"},"finish_reason":"stop"}]}`)
		}
	}))
	defer server.Close()

	c := localChat(t)
	m := agent.Model{ID: "test", URL: server.URL, NoAuth: true}

	c.cfg.Models["main"] = m
	if err := c.agent.ApproveConnection("main", m); err != nil {
		t.Fatal(err)
	}

	c.cfg.Recap = agent.RecapSettings{Enabled: true, Model: "main"}
	c.cfg.UI.Statusline = config.Statusline{Left: []config.Widget{config.WidgetSession}, Right: []config.Widget{}}
	c.cfg.NoColor = true
	enter := func(text string) tea.Cmd {
		c.setInput(text)
		return c.key(tea.KeyMsg{Type: tea.KeyEnter})
	}
	check := func(title string) {
		t.Helper()

		if got := c.status(); got != title {
			t.Fatalf("status %q, want %q", got, title)
		}
	}
	cmd := enter("Initial question")

	check("Initial question")
	enter("/rename Мой чат")
	c.Update(cmd())
	check("Мой чат")
	enter("/rename")

	if got := c.editor.Value(); got != "/rename Мой чат" {
		t.Fatal(got)
	}

	cmd = enter("/recap")
	enter("/resume")
	c.Update(cmd())

	if c.browser == nil || len(c.browser.sessions) != 1 || c.browser.sessions[0].SuggestedTitle != "Automatic title" {
		t.Fatal(c.View())
	}

	c.key(tea.KeyMsg{Type: tea.KeyEsc})
	check("Мой чат")
	enter("/session")

	for _, want := range []string{"Manual", "Automatic title", "Up to date"} {
		if !strings.Contains(c.content, want) {
			t.Fatal(c.content)
		}
	}

	enter("/rename --reset")
	check("Automatic title")

	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}

func TestEditLongPromptTitle(t *testing.T) {
	title := agent.InputTitle(agent.Input{Text: strings.Repeat("я", 300)})
	if got := editableTitle(title.Text, title.Source); got != strings.Repeat("я", 254)+"…" {
		t.Fatal(got)
	}
}

func TestAutomaticTitleWithoutRecapConfig(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 5 {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}]}`)
			return
		}

		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "Title:") || !strings.Contains(string(body), `"model":"active"`) {
			t.Error("missing title request or wrong model")
		}

		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Title: `+strings.Repeat("я", 60)+`\nКраткое описание"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	c := localChat(t)

	cfg, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil {
		t.Fatal(err)
	}

	c.cfg.Recap = cfg.Recap
	if err := c.agent.ApproveConnection("main", agent.Model{ID: "active", URL: server.URL, NoAuth: true}); err != nil {
		t.Fatal(err)
	}

	for range 5 {
		if _, err := c.agent.Turn(t.Context(), strings.Repeat("задача ", 65)); err != nil {
			t.Fatal(err)
		}
	}

	cmd := c.startRecap(false)
	if cmd == nil {
		t.Fatal("automatic recap not scheduled")
	}

	c.Update(cmd())

	title := c.agent.Session().DisplayTitle()
	if title.Source != agent.TitleRecap || title.Text != strings.Repeat("я", 50) || calls.Load() != 6 {
		t.Fatal(title, calls.Load())
	}
}
