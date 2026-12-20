// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Workspace keeps writable installations separate from read-only discovery.
type Workspace struct {
	Root string
	dirs []string
}

// Discover scopes project instructions to the nearest Git worktree. Outside Git
// don't implicitly trust arbitrary ancestors such as /tmp.
func Discover(root, home, cwd string) Workspace {
	dirs := []string{home}

	var project []string
	for dir := cwd; dir != home; dir = filepath.Dir(dir) {
		project = append(project, dir)
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			break
		}

		if parent := filepath.Dir(dir); parent == dir || parent == home {
			project = project[:1]
			break
		}
	}

	slices.Reverse(project)

	return Workspace{Root: root, dirs: append(dirs, project...)}
}

func (w Workspace) localSkills(paths map[string]string) error {
	for _, dir := range w.dirs {
		for _, sub := range []string{".agents/skills", ".skills"} {
			root := filepath.Join(dir, sub)
			// Don't follow a project's discovery directories outside the workspace.
			if directory(root) != nil || directory(filepath.Dir(root)) != nil {
				continue
			}

			names, err := List(root)
			if err != nil {
				return err
			}

			for _, name := range names {
				if paths[name] != filepath.Join(w.Root, name, "SKILL.md") {
					paths[name] = filepath.Join(root, name, "SKILL.md")
				}
			}
		}
	}

	return nil
}

// Startup includes scoped instructions and a lightweight index. Skill bodies
// enter the prompt only when selected, or via a subsequent Bash read.
func (w Workspace) Startup(names []string) (string, error) {
	var b strings.Builder

	for _, dir := range w.dirs {
		path := filepath.Join(dir, "AGENTS.md")

		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}

		if err != nil {
			return "", err
		}

		if !info.Mode().IsRegular() {
			continue
		}

		if info.Size() > 128<<10 {
			return "", fmt.Errorf("%s exceeds 128 KiB", path)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}

		if text := strings.TrimSpace(string(data)); text != "" {
			fmt.Fprintf(&b, "\n\nInstructions from %q:\n%s", path, text)
		}
	}

	b.WriteString("\n\nBefore editing in subdirectories, read applicable nested AGENTS.md files. More specific directory instructions take precedence within their scope.")

	paths, err := w.available()
	if err != nil {
		return "", err
	}

	selected, err := instructions(paths, names)
	if err != nil {
		return "", err
	}

	for _, name := range names {
		selectedPath := paths[name]
		for alias, path := range paths {
			if path == selectedPath {
				delete(paths, alias)
			}
		}
	}

	if list := visibleNames(paths); len(list) > 0 {
		b.WriteString("\n\nAvailable skills (metadata only). When relevant, read the listed SKILL.md with Bash before using it. Resolve relative paths from its directory.")

		for _, name := range list {
			fmt.Fprintf(&b, "\n- %s (%q)", name, paths[name])

			if desc := description(paths[name]); desc != "" {
				fmt.Fprintf(&b, ": %s", desc)
			}
		}
	}

	return b.String() + selected, nil
}

// Never use free-form body text as a fallback description.
func description(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()

	s := bufio.NewScanner(io.LimitReader(f, 16<<10))
	if !s.Scan() || strings.TrimSpace(s.Text()) != "---" {
		return ""
	}

	var header strings.Builder

	for s.Scan() {
		if s.Text() == "---" {
			var meta struct {
				Description string `yaml:"description"`
			}
			if yaml.Unmarshal([]byte(header.String()), &meta) != nil {
				return ""
			}

			desc := []rune(strings.Join(strings.Fields(meta.Description), " "))

			return string(desc[:min(len(desc), 512)])
		}

		header.WriteString(s.Text())
		header.WriteByte('\n')
	}

	return ""
}
