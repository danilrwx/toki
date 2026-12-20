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
	return c.frame > 0 && len(c.thread) == 0 && c.cancel == nil && c.editor.Value() == "" && c.picker == "" && len(c.menu) == 0 && c.width >= 42 && c.height >= 11
}

type blink struct{ frame int }

func (c *chat) welcome() tea.Cmd {
	if c.agent.Session().HasTranscript() || !c.cfg.welcomeEnabled() {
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
	blinking := c.frame%14 == 7

	version := c.cfg.version
	if version == "" {
		version = "dev"
	}

	labels := []string{accent.Render("Toki"), dim.Render(version)}
	if c.welcomeUpdate != "" {
		labels = append(labels, c.welcomeUpdate)
	}

	available := c.height - len(labels) - 2

	var lines []string

	bodyWidth := 0

	switch {
	case available >= 17 && c.width >= 46:
		lines = largeMascot(blinking)
		bodyWidth = 29
	case available >= 13:
		lines = mediumMascot(blinking)
		bodyWidth = 24
	default:
		eye := "⠳⠇"
		if blinking {
			eye = "⠒⠂"
		}

		lines = []string{
			" ⣠⠴⠒⠢⣄",
			"⠜⠋⠉⣩⠞⠉⠙⢦",
			" ⢀⠞⠁ " + eye + "⠈⠳⣄",
			" ⠘⠤⠄⠠⠄⠂⠘⠉⠢⣳",
		}
	}

	// Center the body over the labels, leaving room for the beak on the right.
	width := 0
	for _, line := range lines {
		width = max(width, ansi.StringWidth(line))
	}

	left := (c.width - width) / 2
	if bodyWidth > 0 {
		left = min((c.width-bodyWidth)/2, c.width-width)
	}

	pad := strings.Repeat(" ", max(0, left))
	for i, line := range lines {
		lines[i] = pad + ansi.Truncate(line, c.width-len(pad), "…")
	}

	if available > len(lines) {
		lines = append(lines, "")
	}

	for _, label := range labels {
		label = ansi.Truncate(label, c.width-2, "…")
		lines = append(lines, strings.Repeat(" ", (c.width-ansi.StringWidth(label))/2)+label)
	}

	space := c.height - len(lines)

	return strings.Repeat("\n", space/2) + strings.Join(lines, "\n") + strings.Repeat("\n", space-space/2)
}

func mediumMascot(blinking bool) []string {
	brow, eye := "⡶⣤⢤", "⠙⠚⠋"
	if blinking {
		brow, eye = "⠲⠤⠤", "   "
	}

	return []string{
		"    ⢀⣠⠴⠒⠒⠒⠒⠒⠦⣄⡀",
		"   ⠐⠛⠉⠉⠉⠉⠉⠙⠒⠤⣀⠙⠲⣄",
		"     ⢀⣠⠤⠖⠒⠚⠉⠑⢚⣓⡤⠬⠧⠤⠤⣀⡀",
		"   ⣠⣶⠿⠒⠋⠉⠉⠉⣩⠟⠉       ⠉⠳⡀",
		" ⢠⡾⠋     ⣠⠞⠁     ⠐⠒" + brow + "⠄⢳",
		"       ⣠⡴⠁         " + eye + " ⠈⠓⠦⣄",
		"     ⢀⡤⠋             ⢀⣤⢤⣀⣀ ⠙⢦⡀",
		"   ⢀⡴⠋                ⢸  ⠈⠙⠲⢤⡙⢦",
		"  ⢠⠏                  ⠈⢇     ⠙⢦⣣",
		" ⢠⠇                    ⢸       ⠱⣇",
		" ⢸                     ⡞        ⠙",
		" ⠘⢦⣀                ⢀⡠⠞⠁",
		"   ⠈⠉⠉⠑⠒⠒⠒⠦⠤⠤⠤⠤⠤⠤⠒⠒⠋⠉",
	}
}

func largeMascot(blinking bool) []string {
	eye, lid := "⢸⡀⠿⣹", "⠉⠉⠁"
	if blinking {
		eye, lid = "  ⠉⠉", "   "
	}

	return []string{
		"     ⣀⡤⠔⠒⠒⠒⠒⠒⠦⢤⣀",
		"  ⢀⡴⠯⠓⠒⠒⠒⠒⠒⠦⠤⣀⡀⠈⠑⠦⣀",
		"           ⢀⣀⣀⣉⡳⢤⡀⠈⠳⣄",
		"     ⢀⡠⠴⠒⠉⣉⣁⣀⡀ ⢈⣉⡽⠶⠔⠚⠓⠒⠦⠤⣄⡀",
		"  ⢀⡤⣚⠥⠖⠚⠉⠉⠁  ⣩⠟⠉          ⠈⠳⣄",
		" ⣴⠿⠊⠁      ⣠⠞⠁       ⢀⣀⣀⣀   ⠘⡆",
		"⠚⠁       ⢀⡴⠁           " + eye + "⠉ ⢧⣀",
		"       ⢠⣴⠏              " + lid + "   ⠈⠑⠦⣄",
		"      ⣠⠞⠁                  ⢀⣀⣀⡀   ⠙⢦⡀",
		"    ⣠⠞⠁                   ⠈⢹⡁ ⠉⠙⠒⠦⣄⡀⠉⢢⡀",
		"  ⣠⠞⠁                       ⢧      ⠙⠲⣄⠹⡄",
		" ⡰⠁                         ⠈⡆       ⠈⠳⡜⣆",
		"⣸⠁                           ⡇         ⠘⣾⡄",
		"⡇                            ⡇          ⠈⡇",
		"⣇                           ⡼⠁",
		"⠘⠦⣀⡀                     ⣀⠴⠊",
		"   ⠉⠉⠉⠑⠒⠒⠒⠤⠤⠤⠤⠤⠤⠤⠤⠤⠤⠤⠔⠒⠚⠉",
	}
}
