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
	_ "embed"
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
	if c.ibisHeight() >= ibisHeight {
		delay = 110 * time.Millisecond
	} else if frame%14 == 7 {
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
	case c.ibisHeight() >= ibisHeight:
		lines = scaleIbis(midnightIbis[max(0, c.frame-1)%len(midnightIbis)], c.ibisHeight())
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

const (
	ibisWidth  = 39
	ibisHeight = 19
)

func (c *chat) ibisHeight() int {
	// Reserve two label rows and two rows of breathing room.
	available := c.height - 4
	if c.welcomeUpdate != "" {
		available--
	}

	return min(2*ibisHeight, available, (c.width-2)*ibisHeight/ibisWidth)
}

// The supplied Midnight Unix demo has 22 rows per frame. Keep the
// Braille ibis, not the demo's ASCII wave, text or terminal controls.
//
//go:embed midnight.txt
var midnightArt string

var midnightIbis = func() [][ibisHeight][ibisWidth]rune {
	const frameHeight, firstColumn = 22, 18

	rows := strings.Split(strings.TrimSuffix(midnightArt, "\n"), "\n")
	frames := make([][ibisHeight][ibisWidth]rune, 0, len(rows)/frameHeight)

	for start := 0; start+frameHeight <= len(rows); start += frameHeight {
		var art [ibisHeight][ibisWidth]rune
		for y, row := range rows[start : start+ibisHeight] {
			cells := []rune(row)

			for x := range art[y] {
				if i := x + firstColumn; i < len(cells) && cells[i] >= '⠁' && cells[i] <= '⣿' {
					art[y][x] = cells[i] - '⠀'
				}
			}
		}

		frames = append(frames, art)
	}

	return frames
}()

// These fine lines sit inside the swept crest and down the neck. Coordinates
// are Braille dots at 2× scale, where a strand can be thinner than a source dot.
var ibisFeatherLines = func() [8 * ibisHeight][4 * ibisWidth]bool {
	var engraving [8 * ibisHeight][4 * ibisWidth]bool

	for _, curve := range [...][6]int{
		{37, 29, 53, 26, 73, 29},
		{48, 34, 66, 30, 82, 33}, // crest
		{85, 54, 91, 51, 96, 54},
		{85, 59, 92, 56, 100, 58}, // cheek
		{83, 79, 98, 107, 76, 126},
		{89, 84, 105, 109, 81, 132},
		{94, 94, 111, 113, 90, 133},
		{100, 103, 116, 117, 101, 133},
	} {
		const steps = 64
		for t := range steps + 1 {
			u := steps - t
			x := (u*u*curve[0] + 2*u*t*curve[2] + t*t*curve[4] + steps*steps/2) / (steps * steps)
			y := (u*u*curve[1] + 2*u*t*curve[3] + t*t*curve[5] + steps*steps/2) / (steps * steps)
			engraving[y][x] = true
		}
	}

	return engraving
}()

// Scale the Braille dots, not the characters. Repeating characters
// would tile each cell's dot pattern rather than enlarge the drawing.
func scaleIbis(frame [ibisHeight][ibisWidth]rune, height int) []string {
	width := ibisWidth * height / ibisHeight
	lines := make([]string, height)
	row := make([]rune, width)
	dots := [4][2]rune{{1, 8}, {2, 16}, {4, 32}, {64, 128}}

	solid := func(x, y int) bool { return frame[y/4][x/2]&dots[y%4][x%2] != 0 }
	detailed := height >= 3*ibisHeight/2

	for y := range lines {
		for x := range row {
			var mask rune

			for dy, pair := range dots {
				sy := (4*y + dy) * ibisHeight / height

				for dx, bit := range pair {
					sx := (2*x + dx) * ibisWidth / width
					if !solid(sx, sy) {
						continue
					}

					// Etch only inside dense plumage. Keep the outline and any
					// existing fine details intact as the ibis moves.
					if detailed && ibisFeatherLines[(4*y+dy)*2*ibisHeight/height][(2*x+dx)*2*ibisWidth/width] &&
						solid(sx-1, sy) && solid(sx+1, sy) && solid(sx, sy-1) && solid(sx, sy+1) {
						continue
					}

					mask |= bit
				}
			}

			row[x] = ' '
			if mask != 0 {
				row[x] = '⠀' + mask
			}
		}

		lines[y] = string(row)
	}

	return lines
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
