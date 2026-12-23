// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"os"
	"path/filepath"
)

// Catalogs owns the link generations for one CLI run. Reload cannot remove
// earlier generations: a running Bash command may still use one.
type Catalogs struct{ root string }

func (c *Catalogs) Close() error {
	if c.root == "" {
		return nil
	}

	return os.RemoveAll(c.root)
}

func (c *Catalogs) Prepare(w Workspace, mode string) (Workspace, error) {
	paths, err := w.available()
	if err != nil {
		return w, err
	}

	w.paths, w.mode, w.SkillDir = paths, mode, ""
	if len(paths) == 0 {
		return w, nil
	}

	if c.root == "" {
		tmp, err := filepath.Abs(os.TempDir())
		if err != nil {
			return w, err
		}

		c.root, err = os.MkdirTemp(tmp, "toki-skills-*")
		if err != nil {
			return w, err
		}
	}

	dir, err := os.MkdirTemp(c.root, "catalog-*")
	if err != nil {
		return w, err
	}

	for name, path := range paths {
		if path == "" {
			continue
		}

		target, err := filepath.Abs(path)
		if err != nil {
			return w, err
		}

		link := filepath.Join(dir, name)
		if filepath.Base(target) == "SKILL.md" {
			err = os.Symlink(filepath.Dir(target), link)
		} else if err = os.Mkdir(link, 0o700); err == nil {
			// A trusted SKILL.md link may resolve to a differently named file.
			err = os.Symlink(target, filepath.Join(link, "SKILL.md"))
		}

		if err != nil {
			return w, err
		}
	}

	w.SkillDir = dir

	return w, nil
}

func (w *Workspace) SetDiscovery(mode string) { w.mode = mode }
