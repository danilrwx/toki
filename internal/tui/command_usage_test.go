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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCommandUsageRankingAndPersistence(t *testing.T) {
	dir := t.TempDir()
	c := testChat(t)
	c.cfg.Paths.Config = dir
	now := time.Now()
	c.recordSlashUsage("/statusline", now.Add(-90*24*time.Hour))
	c.recordSlashUsage("/status", now)
	c.recordSlashUsage("/status", now)
	c.recordSlashUsage("/unknown secret", now)
	c.setInput("/stat")

	if len(c.menu) < 2 || c.menu[0].value != "/status" || c.menu[1].value != "/statusline" {
		t.Fatalf("ranking: %#v", c.menu)
	}

	c.recordSlashUsage("/statusline", now)
	c.recordSlashUsage("/statusline", now)
	c.recordSlashUsage("/statusline", now)
	c.setInput("/status")

	if c.menu[0].value != "/status" {
		t.Fatalf("exact match: %#v", c.menu)
	}

	c.setInput("/stat")

	if c.menu[0].value != "/statusline" {
		t.Fatalf("frequency: %#v", c.menu)
	}

	other := testChat(t)
	other.cfg.Paths.Config = dir
	other.cfg.Paths.Project = t.TempDir()
	other.commandUsage = readCommandUsage(dir)
	other.setInput("/stat")

	if other.menu[0].value != "/statusline" {
		t.Fatalf("restart: %#v", other.menu)
	}

	data, err := os.ReadFile(filepath.Join(dir, "command-usage.json"))
	if err != nil || strings.Contains(string(data), "secret") {
		t.Fatalf("saved data: %s, %v", data, err)
	}
}

func TestCommandUsageTracksExecutionNotSuggestions(t *testing.T) {
	c := testChat(t)
	c.cfg.Paths.Config = t.TempDir()
	c.setInput("/statusline")

	if len(readCommandUsage(c.cfg.Paths.Config)) != 0 {
		t.Fatal("suggestion counted")
	}

	c.execute(c.editor.Value())

	if readCommandUsage(c.cfg.Paths.Config)["/statusline"].Weight != 1 {
		t.Fatal("execution not counted")
	}
}
