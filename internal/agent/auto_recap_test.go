// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecapWorker(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		data := string(body)
		if strings.Contains(data, "PRIVATE") || strings.Contains(data, `"tools"`) || !strings.Contains(data, `"model":"zdr/gpt-6-luna"`) || !strings.Contains(data, `"max_completion_tokens":150`) || strings.Contains(data, `"max_tokens"`) || !strings.Contains(data, `"reasoning_effort":"none"`) {
			t.Error("unexpected request")
		}

		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Title: Saved title\nSaved summary"},"finish_reason":"stop"}],"usage":{"prompt_tokens":60,"completion_tokens":7}}`)
	}))
	defer server.Close()

	home := t.TempDir()

	s, err := OpenSessionAt(home, home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	m := Model{ID: "large", URL: server.URL, NoAuth: true}

	a, err := s.Start(m, "main", nil, "PRIVATE")
	if err != nil {
		t.Fatal(err)
	}

	m.ID = "zdr/gpt-6-luna"
	settings := RecapSettings{Enabled: true}

	add := func() {
		s.Messages = append(s.Messages, message{Role: "user", Content: strings.Repeat("task ", 100)}, message{Role: "assistant", Content: "done", Reply: &ReplyStats{}})
	}
	for range 4 {
		add()
	}

	if a.PrepareRecap(settings, m, false) != nil {
		t.Fatal("early request")
	}

	add()

	if a.PrepareRecap(settings, Model{ID: "small", URL: "https://elsewhere.test"}, true) != nil {
		t.Fatal("wrong endpoint")
	}

	explicit := settings
	explicit.AllowOtherConnection, explicit.Model = true, "small"
	other := m
	other.Provider = "other"

	job := a.PrepareRecap(explicit, other, false)
	if job == nil {
		t.Fatal("missing job")
	}

	u := job(t.Context())
	if err := a.SaveRecap(u); err != nil {
		t.Fatal(err)
	}

	if s.Total.Output != 7 || len(s.Daily) != 1 || s.Daily[0].Model != "other/zdr/gpt-6-luna" || a.PrepareRecap(settings, m, false) != nil {
		t.Fatal(s.Total)
	}

	s.Close()

	next, err := s.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()

	list, err := next.List()
	if err != nil || len(list) != 1 || list[0].RecapText != "Saved summary" || list[0].OriginalTitle != next.Title || list[0].Title != "Saved title" {
		t.Fatal("saved recap listing", err, len(list))
	}

	if err := next.Rename("My title"); err != nil {
		t.Fatal(err)
	}

	list, err = next.List()
	if err != nil || len(list) != 1 || list[0].Title != "My title" {
		t.Fatal("lost manual title")
	}

	if text, current := next.SavedRecap(); !current || text != "Saved summary" {
		t.Fatal(text)
	}

	s = next

	a, err = next.Start(Model{ID: "large", URL: server.URL, NoAuth: true}, "main", nil, "PRIVATE")
	if err != nil {
		t.Fatal(err)
	}

	for range 5 {
		add()
	}

	if req := next.recapRequest(settings, false); len(req) != 2 || !strings.Contains(req[1].Content, "Saved summary") || estimateTokens(req) > 1000 {
		t.Fatal("missing incremental recap")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := a.SaveRecap(a.PrepareRecap(settings, m, false)(ctx)); err != nil {
		t.Fatal(err)
	}

	add()

	if a.PrepareRecap(settings, m, false) != nil {
		t.Fatal("retry too soon")
	}
}

func TestLegacyRecapTitle(t *testing.T) {
	s := Session{Messages: []message{{Role: "user", Content: "first question"}}}

	s.Title = "first question"
	if s.manualTitle() {
		t.Fatal("prompt treated as rename")
	}

	s.Title = "custom"
	if !s.manualTitle() {
		t.Fatal("lost old rename")
	}

	if got := (recapDigest{Text: "Обновили меню. Проверили тесты."}).listTitle(); got != "Обновили меню" {
		t.Fatal(got)
	}
}
