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

package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTitleLifecycle(t *testing.T) {
	s := persistedAgent(t, t.TempDir()).Session()

	original := SessionTitle{"test", TitlePrompt}
	if got := s.DisplayTitle(); got != original {
		t.Fatal(got)
	}

	s.Digest = &recapDigest{Title: "Suggested", Text: "Summary", After: len(s.Messages)}
	for _, title := range []string{"first", "second"} {
		if err := s.Rename(title); err != nil {
			t.Fatal(err)
		}
	}

	check := func(want SessionTitle) {
		t.Helper()

		if got := s.DisplayTitle(); got != want {
			t.Fatal(got)
		}

		list, err := s.List()
		if err != nil || len(list) != 1 || list[0].Title != want.Text || list[0].TitleSource != want.Source || list[0].OriginalTitle != "test" || list[0].SuggestedTitle != "Suggested" || list[0].RecapText != "Summary" {
			t.Fatal(list, err)
		}
	}
	manual := SessionTitle{"second", TitleManual}
	check(manual)

	s.store = failingStore{}
	if err := s.ResetTitle(); err == nil {
		t.Fatal("reset should fail")
	}

	check(manual)

	s.store = nil
	s.Close()

	reopened, err := s.OpenSaved(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()

	s = reopened

	check(manual)

	auto := SessionTitle{"Suggested", TitleRecap}
	if got := s.AutoTitle(); got != auto {
		t.Fatal(got)
	}

	if err := s.ResetTitle(); err != nil {
		t.Fatal(err)
	}

	check(auto)

	s.Digest = nil
	if got := s.DisplayTitle(); got != original {
		t.Fatal(got)
	}
}

func TestLegacyTitleRecovery(t *testing.T) {
	for _, flag := range []string{"", `,"manual_title":true`} {
		root := t.TempDir()

		dir := filepath.Join(root, "chat-1")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}

		journal := `{"role":"system"}
{"role":"user","content":"original"}
{"role":"assistant","content":"answer"}
`
		if err := writePrivate(dir, "messages.jsonl", []byte(journal)); err != nil {
			t.Fatal(err)
		}

		meta := fmt.Sprintf(`{"alias":"test","journal_bytes":%d,"title":"custom"%s}`, len(journal), flag)
		if err := writePrivate(dir, "session.json", []byte(meta)); err != nil {
			t.Fatal(err)
		}

		base := Session{root: root}

		list, err := base.List()
		if err != nil || len(list) != 1 || list[0].Title != "custom" || list[0].OriginalTitle != "original" {
			t.Fatal(list, err)
		}

		if err := base.RenameSaved("chat-1", "changed"); err != nil {
			t.Fatal(err)
		}

		s, err := base.OpenSaved("chat-1")
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()

		if err := s.ResetTitle(); err != nil {
			t.Fatal(err)
		}

		if got := s.DisplayTitle(); got != (SessionTitle{"original", TitlePrompt}) {
			t.Fatal(got)
		}
	}
}

func TestTitleFallbacks(t *testing.T) {
	s := Session{dir: "chat-42"}
	if got := s.DisplayTitle(); got != (SessionTitle{"chat-42", TitleID}) {
		t.Fatal(got)
	}

	for _, tc := range []struct {
		m    message
		want string
	}{
		{message{Role: "user", Content: "  hello\n\x00world\u202e"}, "hello"},
		{message{Role: "user", Content: "\n   ```go\ntext\n```"}, "Code snippet"},
		{message{Role: "user", Content: ImagePrompt, Images: []string{"private"}}, "Image"},
		{message{Role: "user", Content: strings.Repeat("a ", 250) + "token=abcdefghijk"}, "Sensitive prompt"},
		{message{Role: "user", Images: []string{"private"}}, "Image"},
		{message{Role: "user", LocalBash: true, Content: "private"}, "Local Bash"},
	} {
		s.Messages = []message{tc.m}
		if got := s.DisplayTitle(); got != (SessionTitle{tc.want, TitlePrompt}) {
			t.Fatal(got)
		}
	}
}

func TestLegacySensitiveTitle(t *testing.T) {
	text := strings.Repeat("a ", 250) + "token=abcdefghijk"
	for _, title := range []string{"safe name", clipTitle(text)} {
		s := Session{Messages: []message{{Role: "user", Content: text}}}

		s.Title = title
		if err := s.restoreTitle(); err != nil {
			t.Fatal(err)
		}

		if s.manualTitle() != (title == "safe name") || s.AutoTitle().Text != "Sensitive prompt" {
			t.Fatal("incorrect legacy title migration")
		}
	}
}
