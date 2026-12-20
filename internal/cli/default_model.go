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

package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const defaultModelSuffix = ".default-model"

// A per-config preference does not rewrite user YAML or legacy JSON.
func (cfg *configFile) loadDefaultModel() {
	if cfg.path == "" {
		return
	}

	path := cfg.path + defaultModelSuffix

	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 513 {
		return
	}

	f, err := os.Open(path)
	if err != nil {
		return
	}

	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, 514))
	if err != nil {
		return
	}

	name := strings.TrimSuffix(string(raw), "\n")
	if !validModelID(name) {
		return
	}

	if _, alias, err := cfg.selectModel(name); err == nil {
		cfg.Default = alias
	}
}

func (cfg *configFile) saveDefaultModel(name string) error {
	if cfg.path == "" {
		return errors.New("no configuration file for this chat")
	}

	if _, _, err := cfg.selectModel(name); err != nil {
		return err
	}

	if !validModelID(name) {
		return errors.New("invalid model reference")
	}

	if err := writePreference(cfg.path+defaultModelSuffix, []byte(name+"\n")); err != nil {
		return err
	}

	cfg.Default = name

	return nil
}

func writePreference(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".preference-")
	if err != nil {
		return err
	}

	defer func() { _ = os.Remove(f.Name()) }()

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}

	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}

	return os.Rename(f.Name(), path)
}

func (c *chat) markDefaultModel() {
	name := strings.TrimPrefix(c.menu[c.selected].value, "/model ")
	if err := c.cfg.saveDefaultModel(name); err != nil {
		c.add("! Default model: " + err.Error())
		return
	}

	c.suggest()

	for i, item := range c.menu {
		if item.value == "/model "+name {
			c.selected = i
			break
		}
	}

	c.add("Default model · " + name)
}
