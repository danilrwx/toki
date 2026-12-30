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
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/danilrwx/toki/internal/terminal"
)

func (c *chat) canAnimateMascot() bool {
	return c.frame > 0 && c.cfg.WelcomeEnabled() && len(c.thread) == 0 && c.cancel == nil && c.width >= 24 && c.height >= 10
}

func (c *chat) showMascot() bool {
	return c.canAnimateMascot() && c.ibisHeight(c.inputAreaTop()) >= 4
}

type blink struct{ frame int }

func (c *chat) welcome() tea.Cmd {
	if c.agent.Session().HasTranscript() || !c.cfg.WelcomeEnabled() {
		return nil
	}

	c.frame++

	return c.animate()
}

func (c *chat) animate() tea.Cmd {
	if !c.canAnimateMascot() {
		return nil
	}

	frame := c.frame

	return tea.Tick(110*time.Millisecond, func(time.Time) tea.Msg { return blink{frame} })
}

func (c *chat) mascot(height int) string {
	version := c.cfg.Version
	if version == "" {
		version = "dev"
	}

	labels := []string{terminal.Accent.Render("Toki"), terminal.Dim.Render(version)}
	if c.welcomeUpdate != "" {
		labels = append(labels, c.welcomeUpdate)
	}

	frame := (c.frame - 1) % len(midnightFrames)
	bird := scaleIbis(midnightFrames[frame], c.ibisHeight(height))
	lines, width := midnightLayers(frame, bird, c.width, height-len(labels)-1)
	pad := strings.Repeat(" ", (c.width-width)/2)

	for y, line := range lines {
		lines[y] = pad + strings.TrimRight(line, " ")
	}

	if c.editor.Value() == "" && c.width >= 48 && len(lines)+len(labels)+2 <= height {
		labels = append(labels, terminal.Dim.Render("/ Commands · @ Files · ! Shell · "+c.modelShortcut()+" Models"))
	}

	lines = append(lines, "")

	for _, label := range labels {
		label = ansi.Truncate(label, c.width-2, "…")
		lines = append(lines, strings.Repeat(" ", (c.width-ansi.StringWidth(label))/2)+label)
	}

	space := height - len(lines)

	return strings.Repeat("\n", space/2) + strings.Join(lines, "\n") + strings.Repeat("\n", space-space/2)
}

const (
	ibisWidth  = 39
	ibisHeight = 19
	waveWidth  = 79
	waveHeight = 22
)

func (c *chat) ibisHeight(height int) int {
	// Reserve two label rows and two rows of breathing room.
	available := height - 4
	if c.welcomeUpdate != "" {
		available--
	}

	return min(2*ibisHeight, available, (c.width-2)*ibisHeight/ibisWidth)
}

// Keep the Braille ibis from the Midnight Unix demo.
//
//go:embed midnight.txt
var midnightArt string

var midnightFrames = func() [][ibisHeight][ibisWidth]rune {
	const firstColumn, frameHeight = 18, 22

	rows := strings.Split(strings.TrimSuffix(midnightArt, "\n"), "\n")
	frames := make([][ibisHeight][ibisWidth]rune, 0, len(rows)/frameHeight)

	for start := 0; start+frameHeight <= len(rows); start += frameHeight {
		var frame [ibisHeight][ibisWidth]rune

		for y, row := range rows[start : start+ibisHeight] {
			for x, ch := range []rune(row) {
				if x >= firstColumn && x < firstColumn+ibisWidth && ch >= '⠁' && ch <= '⣿' {
					frame[y][x-firstColumn] = ch - '⠀'
				}
			}
		}

		frames = append(frames, frame)
	}

	return frames
}()

func midnightLayers(frame int, bird []string, width, height int) ([]string, int) {
	if width < waveWidth || height < waveHeight {
		return bird, ansi.StringWidth(bird[0])
	}

	// Expand the viewport, not the wave. Keep the same center and cell spacing.
	birdTop := (height - len(bird)) / 2
	origin := (height-waveHeight)/2 + waveHeight - 1
	lines := make([]string, height)

	for y := range lines {
		var foreground string
		if i := y - birdTop; i >= 0 && i < len(bird) {
			foreground = bird[i]
		}

		lines[y] = waveRow(foreground, width, func(x int) byte {
			return ripple(x-width/2, y-origin, frame)
		})
	}

	return lines, width
}

func waveRow(foreground string, width int, dotAt func(int) byte) string {
	bird := []rune(foreground)
	left := (width - len(bird)) / 2

	var row strings.Builder

	var background strings.Builder

	for x := range width {
		if i := x - left; i >= 0 && i < len(bird) && bird[i] != ' ' {
			row.WriteString(dimWave(background.String()))
			background.Reset()
			row.WriteRune(bird[i])

			continue
		}

		background.WriteByte(dotAt(x))
	}

	row.WriteString(dimWave(strings.TrimRight(background.String(), " ")))

	return row.String()
}

// Rings propagate from one point at the bottom center. Compute the radius
// at each column so a ring continues beyond the pane without repeating.
func ripple(x, y, frame int) byte {
	const spacing = 24

	cycle := len(midnightFrames) / 2
	phase := float64(frame%cycle) * spacing / float64(cycle)
	// Project the rings onto a sloped plane. The row term keeps the fronts
	// crossing both sides even when circular arcs flatten in a wide pane.
	depth := math.Abs(float64(y))
	distance := math.Hypot(float64(x), 1.8*depth) + 2*depth - phase

	if distance >= 0 {
		band := math.Mod(distance, spacing)
		switch {
		case band < 1:
			return '+'
		case band < 2:
			return ':'
		case band < 4:
			return '.'
		}
	}

	return ' '
}

func dimWave(s string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}

	return terminal.Dim.Render(s)
}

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
	visible := func(x, y int) bool {
		sx, sy := x*ibisWidth/width, y*ibisHeight/height
		if height >= ibisHeight {
			return solid(sx, sy)
		}

		// Use coverage when shrinking so thin strokes do not vanish just
		// because they fall between two sample points.
		x1, y1 := (x+1)*ibisWidth/width, (y+1)*ibisHeight/height
		ink := 0

		for py := sy; py < y1; py++ {
			for px := sx; px < x1; px++ {
				if solid(px, py) {
					ink++
				}
			}
		}

		return 3*ink >= (x1-sx)*(y1-sy)
	}
	detailed := height >= 3*ibisHeight/2

	for y := range lines {
		for x := range row {
			var mask rune

			for dy, pair := range dots {
				sy := (4*y + dy) * ibisHeight / height

				for dx, bit := range pair {
					sx := (2*x + dx) * ibisWidth / width
					if !visible(2*x+dx, 4*y+dy) {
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
