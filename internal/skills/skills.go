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

// Package skills installs named skills from a trusted Git snapshot.
package skills

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var namePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

func List(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	var names []string

	for _, entry := range entries {
		if !entry.IsDir() || !namePattern.MatchString(entry.Name()) {
			continue
		}

		file, err := os.Lstat(filepath.Join(root, entry.Name(), "SKILL.md"))
		if err == nil && file.Mode().IsRegular() {
			names = append(names, entry.Name())
		}
	}

	return names, nil
}

// Installer confines Git execution to a replaceable snapshot operation.
type Installer struct {
	Checkout func(context.Context, string, string) (string, error)
}

func (inst Installer) clone(ctx context.Context, repo, dest string) (string, error) {
	if inst.Checkout != nil {
		return inst.Checkout(ctx, repo, dest)
	}

	return checkout(ctx, repo, dest)
}

func (inst Installer) Install(ctx context.Context, root, repo string, names []string) ([]string, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}

	tmp, err := os.MkdirTemp(root, ".install-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	repo, err = source(repo)
	if err != nil {
		return nil, err
	}

	clone := filepath.Join(tmp, "repo")

	commit, err := inst.clone(ctx, repo, clone)
	if err != nil {
		return nil, err
	}

	src := filepath.Join(clone, "skills")
	if err := directory(src); err != nil {
		return nil, err
	}

	if len(names) == 0 {
		names, err = List(src)
		if err != nil {
			return nil, err
		}

		if len(names) == 0 {
			return nil, fmt.Errorf("no skills/*/SKILL.md found")
		}
	}

	stage := filepath.Join(tmp, "stage")
	if err := os.Mkdir(stage, 0o700); err != nil {
		return nil, err
	}

	for _, name := range names {
		if !namePattern.MatchString(name) {
			return nil, fmt.Errorf("invalid skill name: %q", name)
		}

		if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
			return nil, fmt.Errorf("skill destination not available: %s", name)
		}

		dir := filepath.Join(src, name)
		if err := directory(dir); err != nil {
			return nil, err
		}

		if err := record(dir, repo, commit); err != nil {
			return nil, err
		}

		if info, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("missing SKILL.md: %s", name)
		}

		if err := os.Rename(dir, filepath.Join(stage, name)); err != nil {
			return nil, err
		}
	}

	for i, name := range names {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(root, name)); err != nil {
			return names[:i], err
		}
	}

	return names, nil
}

func directory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}

	if !info.IsDir() {
		return fmt.Errorf("not a directory: %s", path)
	}

	return nil
}

func (w Workspace) Instructions(names []string) (string, error) {
	if len(names) == 0 {
		return "", nil
	}

	paths, err := w.available()
	if err != nil {
		return "", err
	}

	text, err := instructions(paths, names)
	if err != nil {
		return "", err
	}

	if err := w.Usage.Record(names, paths); err != nil {
		return "", err
	}

	return text, nil
}

func instructions(paths map[string]string, names []string) (string, error) {
	var b strings.Builder

	for _, name := range names {
		path := paths[name]
		if path == "" {
			return "", fmt.Errorf("unknown or ambiguous skill: %q", name)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}

		fmt.Fprintf(&b, "\n\nSkill %s (%s; resolve relative paths from its directory):\n%s", name, path, data)
	}

	return b.String(), nil
}

func checkout(ctx context.Context, repo, clone string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "-c", "core.hooksPath=/dev/null", "clone", "--quiet", "--no-local", "--depth=1", "--", repo, clone)

	cmd.Env = append(os.Environ(), "GIT_ALLOW_PROTOCOL=file:https:ssh", "GIT_TERMINAL_PROMPT=0")
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git clone: %w (check repository and credentials)", err)
	}

	rev, err := exec.CommandContext(ctx, "git", "-C", clone, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(string(rev)), nil
}
