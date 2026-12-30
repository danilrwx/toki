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

package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"

	"go.yaml.in/yaml/v3"
)

// Edit the source document, never the expanded config with built-in providers,
// discovered models and runtime state. Lock the directory across atomic renames.
func (cfg File) SaveSetting(section, key string, value any) error {
	return cfg.saveSettings(section, setting{key, value})
}

type setting struct {
	key   string
	value any
}

func (cfg File) SaveTheme(name string, code, prompts, input bool) error {
	next := cfg
	next.UI.Theme = name
	next.UI.CodeBackground, next.UI.PromptBackground, next.UI.InputBackground = code, prompts, input

	return next.SaveAppearance(cfg)
}

func (cfg File) saveSettings(section string, settings ...setting) error {
	path, err := filepath.EvalSymlinks(cfg.Path)
	if err != nil {
		return err
	}

	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}

	defer func() { _ = dir.Close() }()

	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	if _, err := (File{Paths: cfg.Paths}).decode(path, raw); err != nil {
		return errors.New("invalid configuration; run tk config validate")
	}

	data := raw

	for _, s := range settings {
		group, key := section, s.key
		if i := strings.LastIndexByte(key, '.'); section == "ui" && i >= 0 {
			group, key = group+"."+key[:i], key[i+1:]
		}

		data, err = editSetting(data, group, key, s.value)
		if err != nil {
			return err
		}
	}

	if _, err := (File{Paths: cfg.Paths}).decode(path, data); err != nil {
		return errors.New("invalid settings change")
	}

	return writePreference(path, data)
}

func editSetting(raw []byte, section, key string, value any) ([]byte, error) {
	if json.Valid(raw) {
		var root map[string]any

		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()

		if err := dec.Decode(&root); err != nil || root == nil {
			return nil, errors.New("expected a JSON object")
		}

		group := root
		for _, name := range strings.Split(section, ".") {
			child, _ := group[name].(map[string]any)
			if child == nil {
				child = map[string]any{}
				group[name] = child
			}

			group = child
		}

		group[key] = value

		return json.MarshalIndent(root, "", "  ")
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}

	node := doc.Content[0]
	for _, name := range append(strings.Split(section, "."), key) {
		if node.Kind != yaml.MappingNode || node.Anchor != "" {
			return nil, errors.New("cannot edit a shared or non-mapping setting")
		}

		var child *yaml.Node

		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == name {
				child = node.Content[i+1]
				break
			}
		}

		if child == nil {
			child = &yaml.Node{Kind: yaml.MappingNode}
			k := new(yaml.Node)
			k.SetString(name)
			node.Content = append(node.Content, k, child)
		}

		node = child
	}

	if node.Anchor != "" {
		return nil, errors.New("cannot change an anchored setting")
	}

	var next yaml.Node
	if err := next.Encode(value); err != nil {
		return nil, err
	}

	next.HeadComment, next.LineComment, next.FootComment = node.HeadComment, node.LineComment, node.FootComment
	*node = next

	var buf bytes.Buffer

	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)

	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}

	if err := enc.Close(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// SaveAppearance commits the editor's visual settings as one preference change.
func (cfg File) SaveAppearance(previous File) error {
	u, old := cfg.UI, previous.UI

	var changes []setting

	change := func(key string, before, after any) {
		if !reflect.DeepEqual(before, after) {
			changes = append(changes, setting{key, after})
		}
	}
	change("profile", old.Profile, u.Profile)
	change("appearance_preset", old.AppearancePreset, u.AppearancePreset)
	change("keymap", old.Keymap, u.Keymap)
	old = previous.WithProfile(u.Profile, u.AppearancePreset, u.Keymap).UI
	visualChanges(&old, &u, func(key string, _, after reflect.Value) {
		changes = append(changes, setting{key, after.Interface()})
	})
	change("theme", old.Theme, u.Theme)
	// YAML encodes a nil slice as []; use null for inherited sides.
	side := func(widgets []Widget) any {
		if widgets == nil {
			return nil
		}

		return widgets
	}
	change("statusline.left", side(old.Statusline.Left), side(u.Statusline.Left))
	change("statusline.right", side(old.Statusline.Right), side(u.Statusline.Right))
	change("notifications", old.Notifications, u.Notifications)

	if len(changes) == 0 {
		return nil
	}

	return cfg.saveSettings("ui", changes...)
}
