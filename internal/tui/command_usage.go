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
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

type commandUse struct {
	Weight float64   `json:"weight"`
	At     time.Time `json:"at"`
}

func (u commandUse) score(now time.Time) float64 {
	if u.At.IsZero() || u.Weight <= 0 || math.IsNaN(u.Weight) || math.IsInf(u.Weight, 0) {
		return 0
	}

	age := max(0, now.Sub(u.At).Hours())

	return u.Weight * math.Exp2(-age/(24*30))
}

func readCommandUsage(dir string) map[string]commandUse {
	result := make(map[string]commandUse)
	if dir == "" {
		return result
	}

	data, err := os.ReadFile(filepath.Join(dir, "command-usage.json"))
	if err == nil {
		_ = json.Unmarshal(data, &result)
	}

	if result == nil {
		return make(map[string]commandUse)
	}

	return result
}

// Only command names are saved, never arguments or chat content. Failure to
// save usage must not prevent a command from running.
func (c *chat) recordSlashUsage(name string, now time.Time) {
	if !slices.ContainsFunc(commands, func(item choice) bool { return item.value == name }) {
		return
	}

	if c.commandUsage == nil {
		c.commandUsage = make(map[string]commandUse)
	}

	dir := c.cfg.Paths.Config
	if dir == "" {
		return
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}

	lock, err := os.Open(dir)
	if err != nil {
		return
	}

	defer func() { _ = lock.Close() }()

	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return
	}

	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()

	usage := readCommandUsage(dir)
	usage[name] = commandUse{Weight: usage[name].score(now) + 1, At: now}
	c.commandUsage = usage

	f, err := os.CreateTemp(dir, ".command-usage-*")
	if err != nil {
		return
	}

	defer func() { _ = os.Remove(f.Name()) }()

	if err := errors.Join(json.NewEncoder(f).Encode(usage), f.Close()); err != nil {
		return
	}

	_ = os.Rename(f.Name(), filepath.Join(dir, "command-usage.json"))
}
