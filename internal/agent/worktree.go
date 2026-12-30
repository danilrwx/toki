// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// projectDirectory maps a canonical cwd to the primary checkout only when
// the nearest repository is a registered linked worktree.
func projectDirectory(cwd string) string {
	for dir := cwd; ; dir = filepath.Dir(dir) {
		marker := filepath.Join(dir, ".git")

		_, err := os.Lstat(marker)
		if os.IsNotExist(err) && filepath.Dir(dir) != dir {
			continue
		}
		// Never look past a nested repository, even if its metadata is broken.
		if err != nil {
			return cwd
		}

		admin := worktreePath(marker, "gitdir: ")
		registry := filepath.Dir(admin)

		common := filepath.Dir(registry)
		if filepath.Base(registry) != "worktrees" || filepath.Base(common) != ".git" {
			return cwd
		}

		if worktreePath(filepath.Join(admin, "commondir"), "") != common ||
			worktreePath(filepath.Join(admin, "gitdir"), "") != marker {
			return cwd
		}

		return filepath.Dir(common)
	}
}

// Git resolves relative paths against the directory containing the pointer.
func worktreePath(name, prefix string) string {
	const limit = 64 << 10

	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return ""
	}

	f, err := os.Open(name)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return ""
	}

	path, ok := strings.CutPrefix(strings.TrimRight(string(data), "\r\n"), prefix)
	if !ok || path == "" || strings.ContainsAny(path, "\r\n") {
		return ""
	}

	if !filepath.IsAbs(path) {
		path = filepath.Dir(name) + string(filepath.Separator) + path
	}

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}

	return resolved
}
