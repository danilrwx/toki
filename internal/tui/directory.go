// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/skills"
)

func (c *chat) prepareDirectory(dir string) (skills.Workspace, error) {
	paths := c.cfg.Paths
	w := skills.Discover(filepath.Join(paths.Config, "skills"), paths.Home, dir)
	w.Usage = c.workspace.Usage
	w.Tool, w.Command = c.workspace.Tool, c.workspace.Command

	return c.catalogs.Prepare(w, c.cfg.Skills.Discovery)
}

func (c *chat) useDirectory(dir string, w skills.Workspace) {
	c.cfg.Paths.Project = dir
	c.workspace = w
	c.sessions = nil
	c.files, c.fileDir = nil, ""
	c.git = gitStatus{}
	c.gallery = galleryState{}
}

func (c *chat) cd(path string) tea.Cmd {
	s := c.agent.Session()

	path = strings.TrimSpace(path)
	if path == "" {
		c.add("Directory · " + singleLine(s.WorkingDirectory()))
		return nil
	}

	target, err := s.DirectoryBase(path)
	if err != nil {
		c.add("! " + singleLine(err.Error()))
		return nil
	}

	dir := target.WorkingDirectory()
	if dir == s.WorkingDirectory() {
		c.add("Directory · " + singleLine(dir))
		return nil
	}

	w, err := c.prepareDirectory(dir)
	if err != nil {
		c.add("! " + singleLine(err.Error()))
		return nil
	}

	names := w.RetainSelections(c.workspace, c.startupSkills)

	instructions, err := w.Startup(names)
	if err != nil {
		c.add("! " + singleLine(err.Error()))
		return nil
	}

	c.endRecap()

	if err := c.agent.ChangeDirectory(target, instructions); err != nil {
		c.add("! " + singleLine(err.Error()))
		return nil
	}

	c.useDirectory(dir, w)
	c.startupSkills = names
	c.workspace.Tool, c.workspace.Command = c.cfg.BindSkills(w.SkillDir, w.Load)
	c.agent.SetSkillLoader(c.cfg.LoadSkills)
	c.agent.SetBashEnv(c.cfg.Bash)
	c.agent.SetServers(c.cfg.Servers)
	c.add("Directory · " + singleLine(dir))

	if err := s.TakeSelectionError(); err != nil {
		c.add("! " + singleLine(err.Error()))
	}

	return c.refreshGit()
}
