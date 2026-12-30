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
	"unicode/utf8"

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
	case "ctrl+r", "ctrl+g", "ctrl+q", "ctrl+d":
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

	if reference {
		c.menu = sessionChoices(c.sessions, query, false, true)
		c.groupSessions(c.sessions, time.Now(), false, query)

		return
	}

	if c.browser == nil {
		c.browser = newSessionBrowser(c.ctx, c.agent.Session(), c.sessions, c.screenSize)
	}

	c.browser.filter(query)
}

// Match fields separately: a title must not borrow characters from a chat ID.
func sessionRank(s agent.Summary, query string) int {
	if query == "" {
		return 0
	}

	best := rank(s.Title, query)
	if best == 0 {
		return best
	}

	for _, field := range []string{s.Alias, s.ID, "#" + shortSessionID(s.ID), s.Updated.Local().Format("02 Jan 15:04"), s.RecapText, s.SuggestedTitle, s.OriginalTitle, s.Project, s.Directory} {
		if n := rank(field, query); n >= 0 && (best < 0 || n < best) {
			best = n
		}
	}

	return best
}

// Menu keys are private to the browser. Saved IDs and @@ references stay local.
func sessionKey(project, id string) string {
	if project == "" || id == "" {
		return id
	}

	return project + "\x00" + id
}

func sessionChoices(list []agent.Summary, query string, tree, reference bool) []choice {
	query = strings.ToLower(strings.TrimSpace(query))
	if tree && !reference {
		return sessionTree(list, query)
	}

	var matches [4][]choice

	if !reference {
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

	for _, s := range list {
		if reference {
			if s.Current {
				continue
			}
			// @@ completion is local; a path match would include every chat here.
			s.Project, s.Directory = "", ""
		}

		score := sessionRank(s, query)
		if score < 0 {
			continue
		}

		title := sessionTitle(s)
		if reference {
			label := fmt.Sprintf("%s · %s · #%s · ", s.Updated.Local().Format("02 Jan 15:04"), s.Alias, shortSessionID(s.ID))
			if s.Parent != "" {
				label += "↳ #" + shortSessionID(s.Parent) + " · "
			}

			title = singleLine(label + s.Title)
		}

		matches[score] = append(matches[score], choice{sessionKey(s.Project, s.ID), title})
	}

	return slices.Concat(matches[:]...)
}

func shortSessionID(id string) string { return id[max(0, len(id)-5):] }

// Filter before drawing connectors: hidden siblings must not leave dangling lines.
func sessionTree(list []agent.Summary, query string) []choice {
	children := make(map[string][]agent.Summary)
	visible := make(map[string]bool)

	for _, s := range list {
		if sessionRank(s, query) < 0 {
			continue
		}

		visible[sessionKey(s.Project, s.ID)] = true
		parent := sessionKey(s.Project, s.Parent)
		children[parent] = append(children[parent], s)
	}

	rows := make([]choice, 0, len(visible))
	seen := make(map[string]bool)

	var walk func(agent.Summary, string, string)

	walk = func(s agent.Summary, connector, indent string) {
		key := sessionKey(s.Project, s.ID)
		if seen[key] {
			return
		}

		seen[key] = true

		title := singleLine(s.Title)
		if title == "" {
			title = "Untitled"
		}

		if s.Current {
			title = "● " + title
		}

		if s.Pinned {
			title = "★ " + title
		}

		if s.Running {
			title += " · Unfinished"
		} else if s.Draft {
			title += " · Draft"
		}

		rows = append(rows, choice{key, connector + title})

		// Keep the nearest ancestor guides visible on deeply nested branches.
		if utf8.RuneCountInString(indent) > 18 {
			indent = "…  " + string([]rune(indent)[6:])
		}

		kids := children[key]
		for i, kid := range kids {
			if i == len(kids)-1 {
				walk(kid, indent+"└─ ", indent+"   ")
			} else {
				walk(kid, indent+"├─ ", indent+"│  ")
			}
		}
	}
	for _, s := range list {
		if visible[sessionKey(s.Project, s.ID)] && !visible[sessionKey(s.Project, s.Parent)] {
			marker := ""
			if s.Parent != "" {
				marker = "↳ "
			}

			walk(s, marker, "")
		}
	}
	// Retain imported cycles without visiting a session twice.
	for _, s := range list {
		key := sessionKey(s.Project, s.ID)
		if visible[key] && !seen[key] {
			walk(s, "↳ ", "")
		}
	}

	return rows
}

func (c *choiceList) groupSessions(list []agent.Summary, now time.Time, browser bool, query string) time.Time {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterday := today.AddDate(0, 0, -1)
	week := today.AddDate(0, 0, -7)

	groups := make(map[string]string, len(list))
	for _, s := range list {
		key := s.ID
		if browser {
			key = sessionKey(s.Project, s.ID)
		}

		switch {
		case browser && s.Pinned:
			groups[key] = "Pinned"
		case !s.Updated.Before(today):
			groups[key] = "Today"
		case !s.Updated.Before(yesterday):
			groups[key] = "Yesterday"
		case !s.Updated.Before(week):
			groups[key] = "2–7 days ago"
		default:
			groups[key] = "Older"
		}
	}

	c.groupBy(query != "", func(id string) string { return groups[id] })

	return today
}
