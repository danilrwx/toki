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

// Personal links are chosen by the user. A checked-out project must not
// be able to put arbitrary files outside its tree into a model request.
func (w Workspace) resolve(path string, personal bool) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}

	if personal {
		return target, nil
	}

	bases := []string{w.dirs[1]}
	if filepath.IsAbs(w.Root) {
		bases = append(bases, filepath.Join(filepath.Dir(w.Root), "shared"))
	}

	for _, base := range bases {
		root, err := filepath.EvalSymlinks(base)
		if err != nil {
			continue
		}

		if rel, err := filepath.Rel(root, target); err == nil && filepath.IsLocal(rel) {
			return target, nil
		}
	}

	return "", os.ErrNotExist
}

// Keep link discovery separate from List, which also validates Git snapshots.
func (w Workspace) discoverSkills(root string, personal bool) (map[string]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	paths := make(map[string]string)

	for _, entry := range entries {
		if !namePattern.MatchString(entry.Name()) || (!entry.IsDir() && entry.Type()&os.ModeSymlink == 0) {
			continue
		}

		path, err := w.resolve(filepath.Join(root, entry.Name(), "SKILL.md"), personal)
		if err != nil {
			continue
		}

		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			paths[entry.Name()] = path
		}
	}

	return paths, nil
}

func (w Workspace) localSkills(paths, personal map[string]string, origins map[string]SkillInfo) error {
	for i, dir := range w.dirs {
		for _, sub := range []string{".agents/skills", ".skills"} {
			root := filepath.Join(dir, sub)
			if directory(root) != nil || directory(filepath.Dir(root)) != nil {
				continue
			}

			found, err := w.discoverSkills(root, i == 0)
			if err != nil {
				return err
			}

			for name, path := range found {
				if personal[name] == "" {
					paths[name] = path
					if origins != nil {
						origins[name] = SkillInfo{Project: i > 0}
					}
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

	for i, dir := range w.dirs {
		path := filepath.Join(dir, "AGENTS.md")

		info, err := os.Lstat(path)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			path, err = w.resolve(path, i == 0)
			if err != nil {
				continue
			}

			info, err = os.Lstat(path)
		}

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
