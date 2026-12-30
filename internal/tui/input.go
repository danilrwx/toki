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
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/danilrwx/toki/internal/agent"
)

// Prefer exact matches, then prefixes, substrings and ordered subsequences.
func rank(text, query string) int {
	text = strings.ToLower(text)
	switch {
	case query == "" || text == query:
		return 0
	case strings.HasPrefix(text, query):
		return 1
	case strings.Contains(text, query):
		return 2
	}

	for _, r := range query {
		_, tail, ok := strings.Cut(text, string(r))
		if !ok {
			return -1
		}

		text = tail
	}

	return 3
}

func filter(items []choice, query string) []choice {
	query = strings.ToLower(strings.TrimSpace(query))

	var groups [4][]choice

	for _, item := range items {
		n := rank(item.value, query)
		if n < 0 && item.detail != "" {
			n = rank(item.detail, query)
		}

		if n >= 0 {
			groups[n] = append(groups[n], item)
		}
	}

	return slices.Concat(groups[:]...)
}

// Only complete a trailing @token. Never read or attach file contents.
func (c *chat) filesMenu(text string) {
	c.mention = ""

	i := strings.LastIndexFunc(text, unicode.IsSpace) + 1
	if i > 0 {
		_, size := utf8.DecodeRuneInString(text[i-1:])
		i += size - 1
	}

	if start, path, ok := homeMention(text, i); ok {
		c.mention = text[start:]
		c.homeFiles(path)

		return
	}

	if c.fileDir != "" {
		c.fileDir = ""
		c.files = nil
	}

	if !strings.HasPrefix(text[i:], "@") {
		c.files = nil
		return
	}

	c.mention = text[i:]
	if strings.HasPrefix(c.mention, "@@") {
		c.sessionMenu(c.mention[2:], true)
		return
	}

	if c.files == nil {
		c.files = []choice{}

		root := c.agent.Session().WorkingDirectory()
		if root == "" {
			root = "."
		}

		err := fs.WalkDir(os.DirFS(root), ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if path == "." {
					return err
				}

				return nil
			}

			if d.IsDir() {
				switch d.Name() {
				case ".git", "node_modules", ".venv", "vendor", "target":
					return fs.SkipDir
				}

				return nil
			}

			if d.Type().IsRegular() && utf8.ValidString(path) && strings.IndexFunc(path, unicode.IsControl) < 0 {
				c.files = append(c.files, choice{path, ""})
			}

			if len(c.files) >= 20000 {
				return fs.SkipAll
			}

			return nil
		})
		if err != nil {
			c.add("! " + err.Error())
		}
	}

	c.menu = filter(c.files, c.mention[1:])
}

// Directory completion leaves the opening quote in the editor until a file
// is selected, so spaces in a parent directory don't end the mention.
func homeMention(text string, start int) (int, string, bool) {
	if i := strings.LastIndex(text, `@"~/`); i >= 0 && tokenBoundary(text, i) {
		if path, err := strconv.Unquote(text[i+1:] + `"`); err == nil {
			return i, path, true
		}
	}

	if strings.HasPrefix(text[start:], "@~/") {
		return start, text[start+1:], true
	}

	if start >= 2 && text[start-2:start] == "@ " && tokenBoundary(text, start-2) && strings.HasPrefix(text[start:], "~/") {
		return start - 2, text[start:], true
	}

	return 0, "", false
}

func tokenBoundary(text string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(text[:i])
	return i == 0 || unicode.IsSpace(r)
}

// Read one directory per navigation step, not the entire home tree.
func (c *chat) homeFiles(path string) {
	dir, q := filepath.Split(path[2:])
	if c.cfg.Paths.Home == "" || !filepath.IsLocal("./"+dir) || !utf8.ValidString(dir) || strings.IndexFunc(dir, unicode.IsControl) >= 0 {
		return
	}

	root := filepath.Join(c.cfg.Paths.Home, dir)
	if c.fileDir != root {
		c.files = nil
		c.fileDir = ""

		// Keep the trailing slash so a non-directory (including a FIFO) cannot be opened.
		f, err := os.Open(root + "/")
		if err != nil {
			return
		}

		entries, _ := f.ReadDir(20000)
		_ = f.Close()

		for _, entry := range entries {
			name := entry.Name()
			if !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
				continue
			}

			if entry.IsDir() {
				name += "/"
			} else if !entry.Type().IsRegular() && entry.Type()&fs.ModeSymlink == 0 {
				continue
			}

			c.files = append(c.files, choice{value: name})
		}

		slices.SortFunc(c.files, func(a, b choice) int { return strings.Compare(a.value, b.value) })
		c.fileDir = root
	}

	c.menu = filter(c.files, q)
	for i := range c.menu {
		c.menu[i].value = "~/" + dir + c.menu[i].value
	}
}

func quoteMention(path string) bool {
	return strings.IndexFunc(path, unicode.IsSpace) >= 0 || strings.ContainsAny(path, `"\`)
}

func (c *chat) completeFile() {
	path := c.menu[c.selected].value
	if strings.HasPrefix(c.mention, "@@") {
		i := slices.IndexFunc(c.sessions, func(s agent.Summary) bool { return s.ID == path })
		if i < 0 {
			return
		}

		selected := c.sessions[i]
		if c.visible() == 0 {
			return
		}

		ref, err := c.agent.Session().ReferenceSelected(selected)
		if err != nil {
			c.sessions = nil
			c.suggest()
			c.add("! " + err.Error())

			return
		}

		c.setInput(strings.TrimSuffix(c.editor.Value(), c.mention) + ref + " ")

		return
	}

	if c.fileDir != "" && strings.HasPrefix(path, "~/") {
		if !strings.HasSuffix(path, "/") {
			if info, err := os.Stat(filepath.Join(c.cfg.Paths.Home, path[2:])); err == nil && info.IsDir() {
				path += "/"
			}
		}

		if strings.HasSuffix(path, "/") {
			if quoteMention(path) {
				path = strings.TrimSuffix(strconv.Quote(path), `"`)
			}

			c.setInput(strings.TrimSuffix(c.editor.Value(), c.mention) + "@" + path)

			return
		}
	}

	if quoteMention(path) {
		path = strconv.Quote(path)
	}

	c.setInput(strings.TrimSuffix(c.editor.Value(), c.mention) + "@" + path + " ")
}

type pasteError struct{ err error }

func (c *composer) foldPaste(text string) string {
	if utf8.RuneCountInString(text) <= 1000 {
		return text
	}

	lines := strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
	c.pasteID++
	label := fmt.Sprintf("[Pasted text #%d, %d lines]", c.pasteID, lines)
	c.pastes = append(c.pastes, label, text)

	return label
}

func (c *composer) expand(text string) string {
	if len(c.pastes) == 0 {
		return text
	}

	return strings.NewReplacer(c.pastes...).Replace(text)
}

// Use saved project conversations instead of another prompt log.
func (c *chat) loadHistory() {
	if c.historyLoaded {
		return
	}

	c.historyLoaded = true

	sessions, err := c.agent.Session().List()
	if err != nil {
		c.add("! " + err.Error())
		return
	}

	seen := make(map[string]bool)
	for _, q := range c.history {
		seen[q.Text] = true
	}

	// Never silently reattach screenshots from a different saved chat.
	var previous []agent.Input

	for _, s := range sessions {
		if s.Current {
			continue
		}

		for q := range s.RecentPrompts {
			if !seen[q] && len(q) <= 65536 {
				seen[q] = true
				previous = append(previous, agent.Input{Text: q})
			}

			if len(previous) == 200 {
				break
			}
		}

		if len(previous) == 200 {
			break
		}
	}

	slices.Reverse(previous)
	c.history = append(previous, c.history...)
	c.pos = len(c.history)
}

func (c *composer) currentInput() agent.Input {
	return agent.Input{Text: c.expand(c.editor.Value()), Images: slices.Clone(c.images)}
}

func (c *chat) setDraft(input agent.Input) {
	c.pastedShell = strings.HasPrefix(input.Text, "!")
	c.images = slices.Clone(input.Images)
	c.pastes = nil
	c.setInput(c.foldPaste(input.Text))
}

func (c *composer) stashDraft() {
	draft := c.currentInput()
	c.draft = &draft
	c.images = nil
	c.pastes = nil
}

func (c *chat) restoreDraft() {
	if c.draft == nil {
		c.setInput("")
		return
	}

	c.setDraft(*c.draft)
	c.draft = nil
}

func (c *chat) quoteDraft(text string) {
	var quote strings.Builder
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		quote.WriteString("> " + line + "\n")
	}

	draft := c.editor.Value()
	if draft != "" {
		draft += "\n\n"
	}

	c.setInput(draft + c.foldPaste(quote.String()) + "\n")
}

// Complete a literal final argument without evaluating any shell syntax.
func (c *chat) completeShellPath(value string) {
	line := c.editor.LineInfo()
	if line.StartColumn+line.ColumnOffset != utf8.RuneCountInString(value) || c.editor.LineCount() != 1 {
		return
	}

	var word strings.Builder

	escaped, argument := false, false

	for _, r := range value {
		switch {
		case escaped:
			word.WriteRune(r)

			escaped = false
		case r == '\\':
			escaped = true
		case r == ' ' || r == '\t':
			word.Reset()

			argument = true
		case strings.ContainsRune("'\"`$", r):
			return
		default:
			word.WriteRune(r)
		}
	}

	if !argument || escaped {
		return
	}

	dir, prefix := filepath.Split(word.String())

	root := dir
	if !filepath.IsAbs(root) {
		root = filepath.Join(c.agent.Session().WorkingDirectory(), root)
	}

	f, err := os.Open(root + "/")
	if err != nil {
		return
	}

	entries, err := f.ReadDir(20001)
	_ = f.Close()

	if err != nil || len(entries) > 20000 {
		return
	}

	var match string

	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || prefix == "" && strings.HasPrefix(name, ".") || !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			continue
		}

		if match == "" {
			match = name
			if entry.IsDir() {
				match += "/"
			}

			continue
		}

		for !strings.HasPrefix(name, match) {
			_, n := utf8.DecodeLastRuneInString(match)
			match = match[:len(match)-n]
		}

		if match == prefix {
			return
		}
	}

	if len(match) <= len(prefix) {
		return
	}

	var suffix strings.Builder

	for _, r := range match[len(prefix):] {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("./_-", r) {
			suffix.WriteByte('\\')
		}

		suffix.WriteRune(r)
	}

	c.editor.InsertString(suffix.String())
	c.suggest()
}
