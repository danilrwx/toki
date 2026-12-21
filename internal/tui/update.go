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
	"context"
	"os"
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/update"
)

type (
	updateNotice string
	updateReady  string
)

func welcomeUpdateHint() string {
	if update.CanInstall() {
		return "Updated · restart tk"
	}
	// Only suggest the long command when it resolves to this installation.
	if alias, err := exec.LookPath("toki"); err == nil {
		path, _ := os.Executable()
		a, errA := os.Stat(alias)

		b, errB := os.Stat(path)
		if errA == nil && errB == nil && os.SameFile(a, b) {
			return "toki update"
		}
	}

	return "tk update"
}

func (c *chat) autoUpdate() tea.Cmd {
	if c.stopUpdate != nil {
		c.stopUpdate()
		c.stopUpdate = nil
	}

	version, tr := c.cfg.Version, c.cfg.Transport
	if !c.cfg.UpdatesEnabled() || !update.Stable(version) {
		return nil
	}

	ctx, cancel := context.WithCancel(c.ctx)
	c.stopUpdate = cancel

	return func() tea.Msg {
		defer cancel()

		tag, err := update.Run(ctx, version, true, tr)
		if err != nil {
			if update.Quiet(err) {
				return nil
			}

			return updateNotice("Update failed · " + err.Error())
		}

		if tag == "" {
			return nil
		}

		return updateReady(tag)
	}
}
