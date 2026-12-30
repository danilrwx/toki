// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

func directory(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.IndexFunc(path, unicode.IsControl) >= 0 {
		return "", errors.New("expected an absolute directory path")
	}

	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}

	if !info.IsDir() {
		return "", fmt.Errorf("not a directory: %s", path)
	}

	return path, nil
}

func projectRoot(home, project string) string {
	return filepath.Join(home, ".local", "share", "toki", "sessions", fmt.Sprintf("%x", sha256.Sum256([]byte(project))))
}

func (s *Session) ProjectDirectory() string { return s.paths.project }

// A path cannot be recovered from a legacy project hash. Remember it on
// the next visit, without selecting a session or rewriting its journal.
func (s *Session) rememberProject() error {
	path := filepath.Join(s.root, "project")
	if readProject(path) == s.paths.project {
		return nil
	}

	return writePrivate(s.root, "project", []byte(s.paths.project))
}

func readProject(path string) string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
		return ""
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}

	return string(data)
}

func (s *Session) ProjectBase(project string) (*Session, error) {
	if project == s.paths.project {
		return s, nil
	}

	if !filepath.IsAbs(project) {
		return nil, errors.New("unknown folder: start Toki once in this chat’s original directory")
	}

	base, err := OpenSessionAt(s.paths.home, project, false)
	if err != nil {
		return nil, err
	}

	if base.paths.cwd != project {
		return nil, errors.New("session project has changed")
	}

	if base.paths.project != project {
		// This picker item predates worktree grouping. Only move the selected
		// chat, under its own lock, not the whole directory while browsing.
		base.primaryRoot = base.root
		base.root = projectRoot(s.paths.home, project)
	}

	return base, nil
}

func (s *Session) ListAll() ([]Summary, error) {
	list, err := s.List()
	if err != nil || s.root == "" {
		return list, err
	}

	parent := filepath.Dir(s.root)

	dirs, err := os.ReadDir(parent)
	if errors.Is(err, os.ErrNotExist) {
		return list, nil
	}

	if err != nil {
		return nil, err
	}

	for _, d := range dirs {
		root := filepath.Join(parent, d.Name())
		if !d.IsDir() || len(d.Name()) != 64 || root == s.root {
			continue
		}

		if _, err := hex.DecodeString(d.Name()); err != nil {
			continue
		}

		project := readProject(filepath.Join(root, "project"))
		if project == "" {
			project = d.Name()
		} else if !filepath.IsAbs(project) || projectRoot(s.paths.home, project) != root {
			continue
		}

		other := Session{root: root, paths: projectPaths{home: s.paths.home, project: project, cwd: project}}

		items, err := other.List()
		if err != nil {
			return nil, err
		}

		list = append(list, items...)
	}

	slices.SortStableFunc(list, func(a, b Summary) int { return b.Updated.Compare(a.Updated) })

	return list, nil
}

// Never follow a stale worktree path into a different repository.
func (s *Session) restoreDirectory() {
	s.paths.cwd = s.paths.project

	s.paths.fallback = false
	if s.Directory == "" || s.Directory == s.paths.project {
		return
	}

	if cwd, err := directory(s.Directory); err == nil && cwd == s.Directory && projectDirectory(cwd) == s.paths.project {
		s.paths.cwd = cwd
		return
	}

	s.DirectoryStart = len(s.Messages)
	s.paths.fallback = true
	s.Directory = s.paths.project
}

func (s *Session) DirectoryFallback() bool { return s.paths.fallback }

// Move the locked directory as a unit: transcript, attachments, child
// sessions and output logs retain the same identity and lock inode.
func (a *Agent) ChangeDirectory(target *Session, instructions string) error {
	s := a.session
	if target == nil || target.root == "" || target.dir != "" || target.paths.home != s.paths.home || s.lock == nil || s.childID != 0 || s.Running {
		return errors.New("cannot change session directory")
	}

	if target.paths.cwd == s.paths.cwd {
		return nil
	}
	// A queued child or a cancelled job can still own a session writer.
	if p := s.children; p != nil {
		p.mu.Lock()
		defer p.mu.Unlock()

		if p.cancelParent != nil || slices.ContainsFunc(p.jobs, func(j *childJob) bool { return j.live != nil }) {
			return errors.New("wait for agents to finish before changing directory")
		}
	}

	if t := a.tasks; t != nil {
		t.mu.Lock()
		defer t.mu.Unlock()

		if t.front != nil || slices.ContainsFunc(t.jobs, func(j *task) bool { return j.Ended.IsZero() }) {
			return errors.New("stop background jobs before changing directory")
		}
	}

	if err := s.moveTo(target); err != nil {
		return err
	}

	a.outputDir = filepath.Join(s.dir, "output")
	if s.children != nil {
		s.children.root = filepath.Join(s.dir, "agents")
	}

	if a.tasks != nil {
		a.tasks.dir = a.outputDir
	}

	a.retry = nil
	a.idle = idleBudget{}

	a.pendingSkills = nil
	a.ReloadInstructions(instructions)

	if s.Saved() && !s.DraftOnly {
		s.selectionErr = s.activateAt(time.Now())
	}

	return nil
}

// DirectoryBase resolves a literal /cd path against this chat, never the
// process working directory. No shell expansion or command execution.
func (s *Session) DirectoryBase(path string) (*Session, error) {
	switch {
	case path == "~":
		path = s.paths.home
	case strings.HasPrefix(path, "~/"):
		path = filepath.Join(s.paths.home, path[2:])
	case !filepath.IsAbs(path):
		path = filepath.Join(s.paths.cwd, path)
	}

	return OpenSessionAt(s.paths.home, path, false)
}

func (s *Session) moveTo(target *Session) error {
	if err := os.MkdirAll(target.root, 0o700); err != nil {
		return err
	}

	if err := target.rememberProject(); err != nil {
		return err
	}

	dest := filepath.Join(target.root, s.ID())

	oldDir := s.dir
	if dest != oldDir {
		if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
			return errors.New("session ID already exists or is inaccessible in destination")
		}

		if err := os.Rename(oldDir, dest); err != nil {
			return err
		}

		s.dir = dest
	}

	next := s.sessionMeta

	next.Directory = target.paths.cwd
	if target.paths.cwd != s.paths.cwd {
		next.DirectoryStart = len(s.Messages)
		if next.Cache.Input > 0 {
			next.Cache.DirectoryChanged = true
		}
	}

	if err := s.changePreference(next); err != nil {
		if dest != oldDir {
			if rollback := os.Rename(dest, oldDir); rollback != nil {
				return errors.Join(err, rollback)
			}

			s.dir = oldDir
		}

		return err
	}

	s.paths, s.root = target.paths, target.root

	return nil
}
