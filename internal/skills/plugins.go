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

package skills

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func Plugins(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	var names []string

	for _, entry := range entries {
		if entry.IsDir() && namePattern.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}

	return names, nil
}

func (w Workspace) available() (map[string]string, error) { return w.discoverAvailable(nil) }

type SkillInfo struct {
	Description string
	Project     bool
	Plugin      string
	Skill       string
	Disabled    bool
}

func (w Workspace) AvailableInfo() ([]string, map[string]SkillInfo, error) {
	origins := make(map[string]SkillInfo)

	paths, err := w.discoverAvailable(origins)
	if err != nil {
		return nil, nil, err
	}

	names := visibleNames(paths)
	for name := range origins {
		if origins[name].Disabled {
			names = append(names, name)
		} else if paths[name] == "" {
			delete(origins, name)
		}
	}

	slices.Sort(names)

	for _, name := range names {
		info := origins[name]
		if info.Disabled {
			continue
		}

		info.Description = description(paths[name])
		origins[name] = info
	}

	return names, origins, nil
}

func (w Workspace) discoverAvailable(origins map[string]SkillInfo) (map[string]string, error) {
	root := w.Root

	personal, err := w.discoverSkills(root, true)
	if err != nil {
		return nil, err
	}

	paths := maps.Clone(personal)

	dir := filepath.Join(filepath.Dir(root), "plugins")

	plugins, err := Plugins(dir)
	if err != nil {
		return nil, err
	}

	for _, plugin := range plugins {
		base := filepath.Join(dir, plugin, "skills")

		names, err := List(base)
		if err != nil {
			return nil, err
		}

		for _, n := range names {
			path := filepath.Join(base, n, "SKILL.md")

			id := plugin + ":" + n

			info := SkillInfo{Plugin: plugin, Skill: n}
			if _, err := os.Lstat(w.disabledPath(plugin, n)); err == nil {
				if origins != nil {
					info.Disabled = true
					info.Description = description(path)
					origins[id] = info
				}

				continue
			} else if !os.IsNotExist(err) {
				return nil, err
			}

			paths[id] = path
			if origins != nil {
				origins[id] = info
			}

			if _, ok := paths[n]; !ok {
				paths[n] = path
				if origins != nil {
					origins[n] = info
				}
			} else if personal[n] == "" {
				paths[n] = ""
			}
		}
	}

	if err := w.localSkills(paths, personal, origins); err != nil {
		return nil, err
	}

	return paths, nil
}

func (w Workspace) Available() ([]string, error) {
	paths, err := w.available()
	if err != nil {
		return nil, err
	}

	return visibleNames(paths), nil
}

func visibleNames(paths map[string]string) []string {
	for name, path := range paths {
		_, short, qualified := strings.Cut(name, ":")
		if path == "" || qualified && paths[short] == path {
			delete(paths, name)
		}
	}

	return slices.Sorted(maps.Keys(paths))
}

// StageExtra validates and moves an optional companion manifest into a
// snapshot before the snapshot becomes visible. The caller owns its format.
type StageExtra func(root, name, clone, stage string) (bool, error)

func (inst Installer) InstallPlugin(ctx context.Context, root, repo, name string, update bool, stageExtra StageExtra) (string, error) {
	if update {
		meta, err := checked(root, name)
		if err != nil {
			return "", err
		}

		repo = meta.Source
	}

	repo, err := source(repo)
	if err != nil {
		return "", err
	}

	if name == "" {
		name = strings.TrimSuffix(filepath.Base(repo), ".git")
	}

	if !namePattern.MatchString(name) {
		return "", fmt.Errorf("invalid plugin name: %q", name)
	}

	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}

	dest := filepath.Join(root, name)
	if !update {
		if _, err := os.Lstat(dest); err == nil {
			if _, err := Info(root, name); err == nil {
				return "", fmt.Errorf("plugin %q is already installed; run tk plugins update %s", name, name)
			}

			return "", fmt.Errorf("plugin destination not available: %s", name)
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}

	tmp, err := os.MkdirTemp(root, ".plugin-")
	if err != nil {
		return "", err
	}

	defer func() { _ = os.RemoveAll(tmp) }()

	clone := filepath.Join(tmp, ".repo")

	commit, err := inst.clone(ctx, repo, clone)
	if err != nil {
		return "", err
	}

	stage := filepath.Join(tmp, name)
	if err := os.Mkdir(stage, 0o700); err != nil {
		return "", err
	}

	hasExtra, err := stageExtra(filepath.Dir(root), name, clone, stage)
	if err != nil {
		return "", err
	}

	src := filepath.Join(clone, "skills")
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		if err := directory(src); err != nil {
			return "", err
		}

		if err := os.Rename(src, filepath.Join(stage, "skills")); err != nil {
			return "", err
		}
	}

	if err := record(stage, repo, commit); err != nil {
		return "", err
	}

	names, err := List(filepath.Join(stage, "skills"))
	if err != nil {
		return "", err
	}

	if len(names) == 0 && !hasExtra {
		return "", fmt.Errorf("no skills or MCP servers found")
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	if update {
		_, err = replace(root, tmp, []string{name})
	} else {
		err = os.Rename(stage, dest)
	}

	return name, err
}

// SkillInfo returns the commit of the owning snapshot, also for plugin skills.
func (w Workspace) SkillInfo(name string) (Metadata, error) {
	paths, err := w.available()
	if err != nil {
		return Metadata{}, err
	}

	path := paths[name]
	if path == "" {
		return Metadata{}, fmt.Errorf("unknown or ambiguous skill: %q", name)
	}

	base := filepath.Dir(filepath.Dir(path))
	if base == w.Root && path == filepath.Join(w.Root, name, "SKILL.md") {
		return Info(w.Root, name)
	}

	plugin := filepath.Dir(base)
	if filepath.Dir(plugin) != filepath.Join(filepath.Dir(w.Root), "plugins") {
		return Metadata{Source: path}, nil
	}

	return Info(filepath.Dir(plugin), filepath.Base(plugin))
}

// Independent markers keep preferences outside replaceable plugin snapshots.
func (w Workspace) disabledPath(plugin, skill string) string {
	return filepath.Join(filepath.Dir(w.Root), "disabled-skills", plugin, skill)
}

func (w Workspace) SetDisabled(plugin, skill string, disabled bool) error {
	if !namePattern.MatchString(plugin) || !namePattern.MatchString(skill) {
		return fmt.Errorf("invalid plugin or skill name")
	}

	path := w.disabledPath(plugin, skill)
	if disabled {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}

		if err := os.Mkdir(path, 0o700); !os.IsExist(err) {
			return err
		}
	} else if err := os.Remove(path); !os.IsNotExist(err) {
		return err
	}

	return nil
}
