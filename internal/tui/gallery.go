// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/terminal"
	"go.yaml.in/yaml/v3"
)

type galleryPrompt struct {
	name, description, source, text, star string
	favorite                              bool
}
type galleryState struct {
	items   []galleryPrompt
	preview string
	offset  int
}

func parsePrompt(name, source, body string) galleryPrompt {
	p := galleryPrompt{name: name, source: source, text: body}
	if rest, ok := strings.CutPrefix(body, "---\n"); ok {
		if head, text, ok := strings.Cut(rest, "\n---\n"); ok {
			var meta struct{ Name, Description string }
			if yaml.Unmarshal([]byte(head), &meta) == nil {
				if meta.Name != "" {
					p.name = meta.Name
				}

				p.description = meta.Description
				p.text = text
			}
		}
	}

	p.text = strings.TrimSpace(strings.Map(terminal.Clean, p.text))
	if p.description == "" {
		p.description, _, _ = strings.Cut(p.text, "\n")
	}

	return p
}

func (c *chat) openGallery() {
	dir := filepath.Join(c.cfg.Paths.Config, "prompts")
	items := []galleryPrompt{parsePrompt("Review", "built-in", "Review the current changes for correctness and missing tests. Report findings with file and line references. Do not edit files."), parsePrompt("Investigate", "built-in", "Investigate {{problem}}. Explain the evidence and propose a fix without changing files."), parsePrompt("Simplify", "built-in", "Simplify {{target}} without changing its behavior. Run the relevant tests.")}

	for _, src := range []struct{ name, dir string }{{"personal", dir}, {"project", filepath.Join(c.cfg.Paths.Project, ".toki", "prompts")}} {
		files, err := os.ReadDir(src.dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			c.add("! Cannot read " + src.name + " prompts")
		}

		for _, file := range files {
			name, ok := strings.CutSuffix(file.Name(), ".md")
			if !ok || !file.Type().IsRegular() || len(items) >= 256 {
				continue
			}

			body, err := readPrompt(filepath.Join(src.dir, file.Name()))
			if err != nil || len(body) > 64<<10 {
				continue
			}

			p := parsePrompt(name, src.name, strings.ReplaceAll(string(body), "\r\n", "\n"))
			if p.text != "" {
				items = append(items, p)
			}
		}
	}

	for i, p := range items {
		id := sha256.Sum256([]byte(p.source + "\x00" + p.name))
		items[i].star = filepath.Join(dir, fmt.Sprintf(".%x.star", id))
		_, err := os.Stat(items[i].star)
		items[i].favorite = err == nil
	}

	slices.SortStableFunc(items, func(a, b galleryPrompt) int {
		if a.favorite == b.favorite {
			return 0
		}

		if a.favorite {
			return -1
		}

		return 1
	})
	c.gallery = galleryState{items: items}
	c.pick("prompts")
}

func readPrompt(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	return io.ReadAll(io.LimitReader(f, (64<<10)+1))
}

func (c *chat) galleryMenu(query string) {
	for i, p := range c.gallery.items {
		label := p.name + " · " + p.source + " · " + p.description
		if p.favorite {
			label = "★ " + label
		}

		label = strings.Join(strings.Fields(strings.Map(terminal.Clean, label)), " ")
		if rank(label, query) >= 0 {
			c.menu = append(c.menu, choice{strconv.Itoa(i), label})
		}
	}
}

func writePrompt(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	_, err = f.WriteString(text)

	err = errors.Join(err, f.Close())
	if err != nil {
		_ = os.Remove(path)
	}

	return err
}

func (c *chat) savePrompt(index int) {
	input, ok := c.agent.Session().Input(index)
	if c.picker == "history" {
		input = c.history[index]
		ok = true
	}

	if !ok || len(input.Images) > 0 || len(input.Text) > 64<<10 || strings.TrimSpace(input.Text) == "" {
		c.add("Save a text-only prompt up to 64 KiB")
		return
	}

	name := time.Now().Format("20060102-150405.000") + ".md"
	if err := writePrompt(filepath.Join(c.cfg.Paths.Config, "prompts", name), input.Text); err != nil {
		c.add("! Cannot save prompt")
		return
	}

	c.add("Saved personal prompt · " + name)
}

func (c *chat) galleryKey(key string) bool {
	if key != " " && key != "enter" && key != "tab" && key != "ctrl+f" {
		return false
	}

	if len(c.menu) == 0 {
		return true
	}

	i, _ := strconv.Atoi(c.menu[c.selected].value)
	p := &c.gallery.items[i]

	switch key {
	case " ":
		c.gallery.preview = p.text
		c.gallery.offset = 0
	case "ctrl+f":
		var err error
		if p.favorite {
			err = os.Remove(p.star)
		} else {
			err = writePrompt(p.star, "")
		}

		if err != nil {
			c.add("! Cannot update favorite")
			return true
		}

		p.favorite = !p.favorite
		selected := c.selected
		c.suggest()
		c.selected = selected
	default:
		// Project text must not become a local command or a slash command.
		text := p.text
		if strings.HasPrefix(text, "!") || strings.HasPrefix(text, "/") {
			text = "Prompt: " + text
		}

		c.closePicker()
		c.editor.InsertString(text)
		c.suggest()
	}

	return true
}

func (g galleryState) view(w, h int) string {
	lines := strings.Split(ansi.Hardwrap(g.preview, w, true), "\n")
	n := min(h-1, len(lines))
	start := min(g.offset, len(lines)-n)

	return strings.Join(lines[start:start+n], "\n") + "\n" + ansi.Truncate("↑↓ scroll · Space/Esc back", w, "…")
}
