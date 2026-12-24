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
	_ "embed"
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/skills"
	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) reload() tea.Cmd {
	paths := c.cfg.Paths

	cfg, err := paths.Inspect(c.cfg.Path)
	if err != nil {
		c.add("! Invalid config · run tk doctor")
		return nil
	}

	cfg.Version, cfg.NoColor = c.cfg.Version, c.cfg.NoColor
	cfg.LoadCatalogs()

	cfg.Servers, err = cfg.LoadServers(paths.Config)
	if err != nil {
		c.add("! Cannot load MCP configuration")
		return nil
	}

	workspace := skills.Discover(filepath.Join(paths.Config, "skills"), paths.Home, paths.Project)
	workspace.Usage = c.workspace.Usage

	workspace, err = c.catalogs.Prepare(workspace, cfg.Skills.Discovery)
	if err != nil {
		c.add("! Cannot prepare skill links")
		return nil
	}

	workspace.Tool, workspace.Command = cfg.BindSkills(workspace.SkillDir, workspace.Load)

	instructions, err := workspace.Startup(c.startupSkills)
	if err != nil {
		c.add("! Cannot load project instructions or skills")
		return nil
	}

	if alias := c.agent.Session().Alias; alias != "" {
		model, _, err := cfg.SelectModel(alias)
		if err != nil {
			c.add("! Active model missing · choose another model before reloading")
			return nil
		}

		if err := c.agent.ReloadModel(model); err != nil {
			c.add("! " + terminal.RequestError(err).Error())
			return nil
		}
	}

	c.stopLimits()

	c.cfg, c.workspace = cfg, workspace
	if cfg.BackgroundTasksEnabled() != (c.tasks != nil) {
		c.resetTasks(c.agent)
	}

	c.agent.Configure(cfg.AgentSettings(c.agent.Session().Alias))
	c.agent.ReloadInstructions(instructions)
	c.expanded = cfg.UI.ShowBash
	c.toolDetails = cfg.UI.ShowBash && cfg.UI.Appearance.DetailedTools

	c.applyAppearance()
	c.view.MouseWheelEnabled = cfg.UI.Mouse == nil || *cfg.UI.Mouse
	c.add(fmt.Sprintf("Reloaded config and skills · %d MCP servers", len(cfg.Servers)))

	if c.view.MouseWheelEnabled {
		return tea.Batch(tea.EnableMouseCellMotion, c.refreshGit())
	}

	return tea.Batch(tea.DisableMouse, c.refreshGit())
}

func (c *chat) selectedSkill() skills.SkillInfo {
	return c.skillInfo[strings.TrimPrefix(c.menu[c.selected].value, "/skills ")]
}

func (c *chat) toggleSkill() {
	info := c.selectedSkill()
	if info.Plugin == "" {
		return
	}

	if err := c.workspace.SetDisabled(info.Plugin, info.Skill, !info.Disabled); err != nil {
		c.skillError = err.Error()
		return
	}

	w, err := c.catalogs.Prepare(c.workspace, c.cfg.Skills.Discovery)
	c.skillInfo = nil
	c.suggest()

	if err != nil {
		c.skillError = "Saved, but cannot refresh skill links · try /reload"
		return
	}

	c.startupSkills = w.RetainSelections(c.workspace, c.startupSkills)
	w.Tool, w.Command = c.cfg.BindSkills(w.SkillDir, w.Load)
	c.workspace = w
	c.agent.SetSkillLoader(c.cfg.LoadSkills)
	c.agent.SetBashEnv(c.cfg.Bash)

	for i, item := range c.menu {
		next := c.skillInfo[strings.TrimPrefix(item.value, "/skills ")]
		if next.Plugin == info.Plugin && next.Skill == info.Skill {
			c.selected = i
			break
		}
	}
}
