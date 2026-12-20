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
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) pick(mode string) {
	if mode == "history" {
		c.loadHistory()
	}

	c.picker = mode
	c.stashDraft()
	c.setInput("")

	if len(c.menu) == 0 {
		c.closePicker()
		c.add("No previous prompts")
	}
}

func elapsedMinutes(d time.Duration) string {
	text := strings.TrimSuffix(d.Truncate(time.Minute).String(), "0s")
	return strings.Replace(text, "h0m", "h", 1)
}

func promptTimeLabel(at, now time.Time) string {
	if at.IsZero() {
		return ""
	}

	at = at.In(now.Location())
	if at.Year() != now.Year() {
		return at.Format("02 Jan 2006 15:04") + " · "
	}

	if at.YearDay() != now.YearDay() {
		return at.Format("02 Jan 15:04") + " · "
	}

	age := max(0, now.Sub(at).Truncate(time.Minute))

	label := "now"
	if age >= time.Minute {
		label = elapsedMinutes(age) + " ago"
	}

	return at.Format("15:04") + " · " + label + " · "
}

func (c *chat) promptMenu(query string) {
	now := time.Now()
	add := func(i int, text string) {
		label := strings.Join(strings.Fields(strings.Map(terminal.Clean, text)), " ")
		if rank(label, query) >= 0 {
			c.menu = append(c.menu, choice{strconv.Itoa(i), label})
		}
	}
	query = strings.ToLower(strings.TrimSpace(query))

	if c.picker == "prompts" {
		c.galleryMenu(query)
		return
	}

	if c.picker == "search" {
		c.searchMenu(query)
		return
	}

	if c.picker == "history" {
		for i := len(c.history) - 1; i >= 0; i-- {
			add(i, imageLabel(len(c.history[i].Images))+c.history[i].Text)
		}
	} else {
		for i := c.agent.Session().MessageCount() - 1; i >= 1; i-- {
			if m, ok := c.agent.Session().Input(i); ok {
				add(i, promptTimeLabel(c.agent.Session().PromptTime(i), now)+imageLabel(len(m.Images))+m.Text)
			}
		}
	}
}

func (c *chat) closePicker() { c.picker = ""; c.restoreDraft(); c.pos = len(c.history) }

func (c *chat) pickKey(k tea.KeyMsg) bool {
	if c.picker == "search" && (k.String() == "tab" || k.String() == "shift+tab") {
		step := 1
		if k.String() == "shift+tab" {
			step = -1
		}

		c.searchFilter = (c.searchFilter + step + len(searchKinds)) % len(searchKinds)
		c.suggest()

		return true
	}

	if c.picker == "prompts" && c.galleryKey(k.String()) {
		return true
	}

	if k.String() == "ctrl+s" && (c.picker == "edit" || c.picker == "history") && len(c.menu) > 0 {
		index, _ := strconv.Atoi(c.menu[c.selected].value)
		c.savePrompt(index)

		return true
	}

	switch k.String() {
	case "esc", "ctrl+c":
		c.closePicker()
		return true
	case "enter", "tab", "e":
		if k.String() == "e" && c.picker != "edit" {
			return false
		}

		if len(c.menu) == 0 {
			return true
		}

		index, err := strconv.Atoi(c.menu[c.selected].value)
		if err != nil {
			return true
		}

		if c.picker == "search" {
			c.jumpToMatch(index)
			return true
		}

		mode := c.picker
		c.picker = ""
		c.draft = nil

		c.pastes = nil
		if mode == "edit" {
			if input, ok := c.agent.Session().Input(index); ok {
				c.editIndex = index
				c.setDraft(input)
			}
		} else {
			c.setDraft(c.history[index])
		}

		c.pos = len(c.history)

		return true
	case "ctrl+r", "ctrl+p", "ctrl+g", "ctrl+q", "ctrl+d":
		return true
	}

	return false
}

func (c *chat) forkForEdit() error {
	_, a, err := c.agent.EditBranch(c.editIndex)
	if err != nil {
		return err
	}

	c.open(a)
	c.add("Edited branch · files unchanged")

	return nil
}

func (c *chat) sessionMenu(query string, reference bool) {
	if c.sessions == nil {
		list, err := c.agent.Session().List()
		if err != nil {
			c.add("! " + err.Error())
			return
		}

		c.sessions = list
	}

	short := func(id string) string { return id[max(0, len(id)-5):] }

	list := c.sessions
	if !reference && !c.resumeTree {
		list = slices.Clone(list)
		slices.SortStableFunc(list, func(a, b agent.Summary) int {
			if a.Pinned == b.Pinned {
				return 0
			}

			if a.Pinned {
				return -1
			}

			return 1
		})
	}

	var levels map[string]int
	if c.resumeTree && !reference {
		list, levels = sessionTree(list)
	}

	for _, s := range list {
		if reference && s.Current {
			continue
		}

		label := fmt.Sprintf("%s · %s · #%s · ", s.Updated.Format("02 Jan 15:04"), s.Alias, short(s.ID))
		if s.Parent != "" {
			label += "↳ #" + short(s.Parent) + " · "
		}

		if s.Current {
			label += "● "
		}

		if !reference && !c.resumeTree {
			day := s.Updated.Local().Format("02 Jan 2006")

			now := time.Now()
			switch day {
			case now.Format("02 Jan 2006"):
				day = "Today"
			case now.AddDate(0, 0, -1).Format("02 Jan 2006"):
				day = "Yesterday"
			}

			if s.Pinned {
				day = "★ " + day
			}

			state := ""
			if s.Current {
				state += "● "
			}

			if s.Running {
				state += "Unfinished · "
			} else if s.Draft {
				state += "Draft · "
			}

			label = day + "  " + s.Updated.Local().Format("15:04") + "  " + state + s.Title + " · " + s.Alias + " · #" + short(s.ID)
		} else {
			label += s.Title
		}

		if depth := levels[s.ID]; depth > 0 {
			label = strings.Repeat("  ", min(10, depth-1)) + "└─ " + label
		}

		if rank(label, strings.ToLower(strings.TrimSpace(query))) >= 0 {
			value := "/resume " + s.ID
			if reference {
				value = s.ID
			}

			c.menu = append(c.menu, choice{value, strings.Map(terminal.Clean, label)})
		}
	}
}

// A deleted parent makes its children roots. Visit each ID at most once,
// including malformed cycles in imported metadata.
func sessionTree(list []agent.Summary) ([]agent.Summary, map[string]int) {
	children := make(map[string][]agent.Summary)

	ids := make(map[string]bool)
	for _, s := range list {
		ids[s.ID] = true
		children[s.Parent] = append(children[s.Parent], s)
	}

	levels := make(map[string]int)
	ordered := make([]agent.Summary, 0, len(list))

	var walk func(agent.Summary, int)

	walk = func(s agent.Summary, level int) {
		if _, seen := levels[s.ID]; seen {
			return
		}

		levels[s.ID] = level

		ordered = append(ordered, s)
		for _, child := range children[s.ID] {
			walk(child, level+1)
		}
	}
	for _, s := range list {
		if !ids[s.Parent] {
			walk(s, 0)
		}
	}

	for _, s := range list {
		walk(s, 0)
	}

	return ordered, levels
}
