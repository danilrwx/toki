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
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSearchPicker(t *testing.T) {
	c := testChat(t)
	c.message("", "Первый ОТВЕТ")
	c.recordCommand("$ echo match")

	for range 24 {
		c.message("", "another line")
	}

	c.setInput("/search ответ")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if c.picker != "search" || len(c.menu) != 1 || !strings.Contains(c.menu[0].detail, "ОТВЕТ") {
		t.Fatal(c.View())
	}

	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if c.view.YOffset != 0 || c.picker != "" || c.cancel != nil || c.editor.Value() != "" {
		t.Fatal(c.View())
	}

	c.setInput("/search match")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if !c.expanded || !strings.Contains(c.View(), "match") {
		t.Fatal(c.View())
	}

	c.setInput("/search missing")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if c.picker != "" || c.editor.Value() != "" {
		t.Fatal("search not closed")
	}
}

func TestSearchFoldedPrompt(t *testing.T) {
	c := testChat(t)
	c.thread = append(c.thread, promptEntry(strings.Repeat("long line\n", 200)+"A rare phrase", 1))
	c.reflow()
	c.setInput("/search RARE")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if !strings.Contains(c.View(), "rare phrase") || !strings.Contains(c.content, "[Image]") {
		t.Fatal(c.View())
	}
}

func TestSearchSourcesAndRepeat(t *testing.T) {
	c := testChat(t)
	c.message(inputPrompt, "needle one")
	c.recordCommand("needle")

	for range 24 {
		c.message("", "other")
	}

	c.message(inputPrompt, "needle two")
	c.setInput("/search needle")

	press := func(key tea.KeyType) { c.Update(tea.KeyMsg{Type: key}) }
	press(tea.KeyEnter)
	press(tea.KeyTab)

	for _, width := range []int{40, 80} {
		c.Update(tea.WindowSizeMsg{Width: width, Height: 16})

		screen := c.View()
		if strings.Contains(screen, "Search · You") != (width >= 48) || strings.Count(screen, "\n") != 15 || !strings.Contains(screen, "other") {
			t.Fatal(screen)
		}
	}

	if len(c.menu) != 2 || !strings.Contains(c.menu[0].detail, "You · needle two") {
		t.Fatal(c.View())
	}

	press(tea.KeyEnter)

	if c.view.YOffset == 0 {
		t.Fatal("wrong first match")
	}

	c.setInput("draft")
	press(tea.KeyF3)

	if c.view.YOffset != 0 || c.editor.Value() != "draft" {
		t.Fatal(c.View())
	}
}
