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
	"strings"
	"unicode"
)

type TitleSource string

const (
	TitleManual TitleSource = "Manual"
	TitleRecap  TitleSource = "Recap"
	TitlePrompt TitleSource = "Prompt"
	TitleID     TitleSource = "ID"
)

type SessionTitle struct {
	Text   string
	Source TitleSource
}

// DisplayTitle and AutoTitle only consult loaded state, including for legacy chats.
func (s *Session) DisplayTitle() SessionTitle {
	if s.manualTitle() && s.Title != "" {
		return SessionTitle{s.Title, TitleManual}
	}

	return s.AutoTitle()
}

func (s *Session) AutoTitle() SessionTitle {
	if d := s.Digest; d != nil {
		if title := d.listTitle(); title != "" {
			return SessionTitle{title, TitleRecap}
		}
	}

	if original := s.originalTitle(); original != "" {
		return SessionTitle{original, TitlePrompt}
	}

	return SessionTitle{s.ID(), TitleID}
}

// ResetTitle removes the override without freezing the current recap into the title.
func (s *Session) ResetTitle() error {
	if !s.manualTitle() {
		return nil
	}

	next := s.sessionMeta
	next.Title = s.originalTitle()
	next.OriginalTitle = ""
	next.ManualTitle = new(false)

	return s.updateMeta(next)
}

func (s *Session) manualTitle() bool {
	if s.ManualTitle != nil {
		return *s.ManualTitle
	}

	return s.Title != "" && s.Title != s.firstTitle() && !PossibleSecret(s.Title)
}

func (s *Session) originalTitle() string {
	if s.OriginalTitle != "" {
		return s.OriginalTitle
	}

	if s.Title != "" && !s.manualTitle() {
		if PossibleSecret(s.Title) {
			return "Sensitive prompt"
		}

		return s.Title
	}

	return s.firstTitle()
}

func (s *Session) firstTitle() string {
	for _, m := range s.Messages {
		if title := s.messageTitle(m); title != "" {
			return title
		}
	}

	if len(s.Failures) > 0 {
		return "Failed request"
	}

	return ""
}

// ImagePrompt is the default text when the user attaches only images.
const ImagePrompt = "Describe the attached screenshot(s)."

// InputTitle previews the first prompt before the session writer commits it.
func InputTitle(input Input) SessionTitle {
	if len(input.Images) > 0 && (strings.TrimSpace(input.Text) == "" || input.Text == ImagePrompt) {
		return SessionTitle{"Image", TitlePrompt}
	}

	return SessionTitle{promptTitle(input.Text), TitlePrompt}
}

func (s *Session) messageTitle(m message) string {
	switch {
	case m.LocalBash:
		return "Local Bash"
	case m.Role == "user":
		return InputTitle(Input{Text: m.Content, Images: m.Images}).Text
	case s.ImportID != "" && m.Role == "assistant":
		return promptTitle(m.Content)
	}

	return ""
}

func clipTitle(text string) string {
	for i := range text {
		if i >= 512 {
			return text[:i] + "…"
		}
	}

	return text
}

func promptTitle(text string) string {
	// Check before clipping so a credential crossing the boundary cannot leak.
	if PossibleSecret(text) {
		return "Sensitive prompt"
	}

	text, _, _ = strings.Cut(strings.TrimSpace(text), "\n")
	if strings.HasPrefix(text, "```") || strings.HasPrefix(text, "~~~") {
		return "Code snippet"
	}

	text = clipTitle(text)
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}

		return r
	}, text)

	return strings.Join(strings.Fields(text), " ")
}

// Metadata-only readers need at most the first input from an older journal.
func (s *Session) restoreTitle() error {
	if s.ManualTitle != nil && !*s.ManualTitle && s.Title != "" && !strings.HasSuffix(s.Title, "…") {
		s.Title = promptTitle(s.Title)
		return nil
	}

	if s.OriginalTitle != "" {
		return nil
	}

	var original, legacy string

	visit := func(m message) bool {
		original = s.messageTitle(m)
		if original == "" {
			return true
		}
		// Compare with the old, unsanitized prompt format only for migration.
		legacy = strings.Join(strings.Fields(clipTitle(m.Content)), " ")

		return false
	}
	if len(s.Messages) > 0 {
		for _, m := range s.Messages {
			if !visit(m) {
				break
			}
		}
	} else if err := s.scan(visit); err != nil {
		return err
	}

	if s.DraftOnly {
		original = "Draft"
	} else if original == "" && len(s.Failures) > 0 {
		original = "Failed request"
	}

	manual := s.Title != "" && s.Title != original && s.Title != legacy && !PossibleSecret(s.Title)
	if s.ManualTitle != nil {
		manual = *s.ManualTitle
	}

	s.ManualTitle = new(manual)
	if manual {
		s.OriginalTitle = original
	} else {
		s.Title = original
	}

	return nil
}
