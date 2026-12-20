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
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func (cfg configFile) welcomeEnabled() bool {
	return os.Getenv("TOKI_WELCOME") != "0" && (cfg.UI.Welcome == nil || *cfg.UI.Welcome)
}

func (c *chat) showMascot() bool {
	return c.frame > 0 && len(c.thread) == 0 && c.cancel == nil && (c.editor.Value() == "" || c.session.Alias == "") && c.width >= 42 && c.height >= 11+c.visible()
}

type blink struct{ frame int }

func (c *chat) welcome() tea.Cmd {
	if c.session.HasTurns() || !c.cfg.welcomeEnabled() {
		return nil
	}

	c.frame++

	return c.animate()
}

func (c *chat) animate() tea.Cmd {
	if !c.showMascot() {
		return nil
	}

	frame := c.frame

	delay := 280 * time.Millisecond
	if frame%14 == 7 {
		delay = 120 * time.Millisecond
	}

	return tea.Tick(delay, func(time.Time) tea.Msg { return blink{frame} })
}

func (c *chat) mascot() string {
	eyes := "● ᴥ ●"
	if c.frame%14 == 7 {
		eyes = "─ ᴥ ─"
	}

	star := "✦"
	if c.frame%8 < 4 {
		star = "·"
	}

	tail := []string{" ▄▀", " ▄ ", " ▀▄", " ▄ "}[(c.frame/2)%4]
	title := accent.Render("Toki") + dim.Render("  "+c.cfg.version)

	hint := dim.Render("@ files  ·  / commands")
	lines := []string{
		marker.Render("  ▄     ▄") + "    " + dim.Render(star),
		marker.Render("  █▀▀▀▀▀█") + "  " + marker.Render(tail) + "   " + title,
		marker.Render(" ▐ ") + eyes + marker.Render(" ▌  █   ") + " " + hint,
		marker.Render("  ▀█▄▄▄█▀▀▀▀▀"),
	}

	pad := strings.Repeat(" ", max(0, (c.width-40)/2))
	for i, line := range lines {
		lines[i] = pad + ansi.Truncate(line, c.width-len(pad), "…")
	}

	return "\n" + strings.Join(lines, "\n") + "\n"
}
