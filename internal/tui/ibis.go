// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/danilrwx/toki/internal/terminal"
)

const (
	ibisTrack     = 40
	ibisTrackRows = ibisGround + 2
	ibisWidthMin  = 48
	ibisLeft      = 2
	ibisGround    = 7

	ibisTickInterval   = 40 * time.Millisecond
	ibisJumpFrameTicks = 2
	ibisCell           = 1000 // Subcell units per terminal column.
	ibisRampTicks      = int(40 * time.Second / ibisTickInterval)
)

var ibisSprites = [...][4]string{
	{"     ⢲⣶⣦⡀", " ⢀⣤⣴⣤⣼⡏⠉⠓⡄", " ⠛⠛⢿⢿⠋", " ⢀⡴⠋ ⠈⢦"},
	{"     ⢲⣶⣦⡀", " ⢀⣤⣴⣤⣼⡏⠉⠓⡄", " ⠛⠛⢿⢿⠋", "   ⠜⠉⠧⠄"},
	{" ⣄⡀ ⢹⣿⠷⣤⡀", " ⣠⣷⣿⣿⣾⠇⠉⠳⡄", " ⠉⠝⠻⠝⠁", ""},
}

var ibisBugs = [...]string{"⣟⣻", "⢾⡷"}

var ibisJump = [...]int{1, 2, 3, 3, 3, 3, 2, 2, 1}

type ibisRun struct {
	bugs                          []int
	next, step, jump, score, best int
	travel                        int // Accumulated movement below one column.
	distance                      int // Whole columns traveled.
	draining                      bool
	timerPending                  bool
}

type ibisTick struct{ run *ibisRun }

type ibisOutcome string

const (
	ibisContinue ibisOutcome = ""
	ibisCrash    ibisOutcome = "Game over"
	ibisComplete ibisOutcome = "Run complete"
	ibisExit     ibisOutcome = "Run ended"
)

func (r *ibisRun) lift() int {
	if r.jump == 0 {
		return 0
	}

	return ibisJump[(r.jump-1)/ibisJumpFrameTicks]
}

func (r *ibisRun) advance() ibisOutcome {
	r.step++
	if !r.draining {
		r.next--
		if r.next <= 0 {
			r.bugs = append(r.bugs, ibisTrack)
			// Use a time gap, so bugs spawn farther apart as the track speeds up.
			r.next = 30 + rand.IntN(19)
		}
	}

	r.travel += r.speed()
	move := r.travel / ibisCell
	r.travel %= ibisCell
	r.distance += move

	lift := r.lift()
	for i := range r.bugs {
		r.bugs[i] -= move
		x := r.bugs[i]
		// Use the body as the hitbox, not the beak or feet.
		if x >= ibisLeft+2 && x <= ibisLeft+6 && lift < 2 {
			return ibisCrash
		}

		if move > 0 && x == ibisLeft+1 {
			r.score++
		}
	}

	if len(r.bugs) > 0 && r.bugs[0] < -1 {
		r.bugs = r.bugs[1:]
	}

	if r.jump > 0 {
		r.jump++
		if r.jump > len(ibisJump)*ibisJumpFrameTicks {
			r.jump = 0
		}
	}

	if r.draining && len(r.bugs) == 0 && r.jump == 0 {
		return ibisComplete
	}

	return ibisContinue
}

func (c *chat) ibisFits() bool {
	// Use the draft's real height, not the editor's temporary height during key handling.
	lines := c.editor.LineCount() + c.editor.LineInfo().Height - 1
	base := c.composerRows() - c.editor.Height() + min(lines, c.editorLimit())

	// Keep at least two transcript lines and the scroll hint above the game.
	return c.width >= ibisWidthMin && c.height >= base+ibisTrackRows+3
}

func (c *chat) ibisRows() int {
	if c.ibis != nil && c.ibisFits() {
		return ibisTrackRows
	}

	return 0
}

func (c *chat) ibisShortcut() bool {
	return c.ibis == nil && c.cfg.IbisShortcutEnabled() && c.operation == answering && c.cancel != nil && !c.stopping && c.ibisFits() && c.activeOverlay() == noOverlay && c.editor.Value() == "" && len(c.images) == 0 && !c.pasting && c.editIndex == 0 && c.picker == "" && c.mention == "" && len(c.menu) == 0
}

func (c *chat) openIbis() tea.Cmd {
	if c.operation != answering || c.cancel == nil || c.stopping {
		return c.showNotice("Play Toki while the agent is working")
	}

	if !c.ibisFits() {
		return c.showNotice("Toki needs a larger terminal")
	}

	c.ibis = &ibisRun{next: 1, best: c.cfg.IbisBest()}

	return c.scheduleIbis()
}

func (c *chat) scheduleIbis() tea.Cmd {
	r := c.ibis
	if r == nil || r.timerPending || !c.ibisFits() {
		return nil
	}

	r.timerPending = true

	return tea.Tick(ibisTickInterval, func(time.Time) tea.Msg { return ibisTick{r} })
}

// Move half a column per tick at the start and one at full speed. Moving at
// most one column per tick keeps bugs from skipping collision or score checks.
func (r *ibisRun) speed() int {
	return ibisCell/2 + (ibisCell/2)*min(r.step, ibisRampTicks)/ibisRampTicks
}

func (c *chat) ibisKey(k tea.KeyMsg) tea.Cmd {
	if k.Paste {
		return nil
	}

	switch k.String() {
	case "esc", "ctrl+c":
		return c.endIbis(ibisExit)
	case " ", "up":
		if c.ibis.jump == 0 && c.ibisFits() {
			c.ibis.jump = 1
		}
	}

	return nil
}

func (c *chat) finishIbisTurn() tea.Cmd {
	if c.ibis == nil {
		return nil
	}

	c.ibis.draining = true
	if !c.ibisFits() || len(c.ibis.bugs) == 0 && c.ibis.jump == 0 {
		return c.endIbis(ibisComplete)
	}

	return nil
}

func (c *chat) endIbis(outcome ibisOutcome) tea.Cmd {
	r := c.ibis
	c.ibis = nil

	best, fresh := r.best, false
	if r.score > r.best {
		best, fresh = c.cfg.SaveIbisBest(c.ctx, r.score)
	}

	summary := fmt.Sprintf("%s · Score %d · Best %d", outcome, r.score, best)
	if fresh {
		summary += " · New best!"
	}

	cmd := c.showNotice(summary)
	c.ibisNotice = c.toast

	return cmd
}

type ibisShade uint8

const (
	ibisBackdrop ibisShade = iota
	ibisBirdInk
	ibisBugInk
)

type ibisPixel struct {
	glyph rune
	shade ibisShade
}

type ibisRow [ibisTrack]ibisPixel

func (row ibisRow) render() string {
	var (
		out strings.Builder
		run [ibisTrack]rune
	)

	for col := 0; col < len(row); {
		pixel := row[col]
		if pixel.glyph == 0 {
			out.WriteByte(' ')

			col++

			continue
		}

		n := 0
		for col < len(row) && row[col].glyph != 0 && row[col].shade == pixel.shade {
			run[n] = row[col].glyph
			n++
			col++
		}

		text := string(run[:n])

		switch pixel.shade {
		case ibisBirdInk:
			out.WriteString(ink(cyan, text))
		case ibisBugInk:
			out.WriteString(ink(gold, text))
		default:
			out.WriteString(terminal.Dim.Render(text))
		}
	}

	return out.String()
}

func (c *chat) ibisView() []string {
	r := c.ibis
	if c.ibisRows() == 0 {
		return nil
	}

	name := "Toki"
	badge := terminal.Marker.Render("◆")

	if r.draining {
		name = "Reply ready"
		badge = ink(green, "✓")
	}

	label := badge + " " + terminal.Accent.Render(name) + fmt.Sprintf(" · Score %02d · Best %02d", r.score, max(r.score, r.best))

	hint := "Space Jump · Esc Back"
	if c.width < 58 {
		hint = "Space · Esc"
	}

	var track [ibisGround + 1]ibisRow

	paint := func(y, x int, text string, shade ibisShade) {
		for _, ch := range text {
			if x >= 0 && x < ibisTrack && ch != ' ' {
				track[y][x] = ibisPixel{ch, shade}
			}

			x++
		}
	}

	// Distant clouds drift more slowly than the tufts on the track.
	const sky = ibisTrack + 8

	cloud := sky - r.distance/4%sky
	paint(1, (36+cloud)%sky-4, "⠈⠙⠚⠉", ibisBackdrop)
	paint(2, (20+cloud)%sky-4, "⠈⠒⠊", ibisBackdrop)

	ground := []rune("─┄┄───────────────┄───────────────────")
	for x := range track[ibisGround] {
		track[ibisGround][x] = ibisPixel{ground[(x+r.distance)%len(ground)], ibisBackdrop}
		if phase := (x + r.distance) % 17; phase == 0 || phase == 5 {
			track[ibisGround-1][x] = ibisPixel{'⡀', ibisBackdrop}
		}
	}

	for _, x := range r.bugs {
		paint(ibisGround-1, x, ibisBugs[r.step/3%len(ibisBugs)], ibisBugInk)
	}

	pose, lift := r.step/6%2, r.lift()
	if lift > 0 {
		pose = 2
	}

	for y, row := range ibisSprites[pose] {
		paint(ibisGround-4-lift+y, ibisLeft, row, ibisBirdInk)
	}

	lines := make([]string, 0, ibisTrackRows)
	lines = append(lines, columns(label, menuHint(hint, c.width), min(c.width, 64)))

	for y, row := range track {
		line := row.render()

		if y == ibisGround && c.width >= 58 {
			pace := 1 + 4*(2*r.speed()-ibisCell)/ibisCell
			line += "  " + terminal.Dim.Render("Pace ") + ink(cyan, strings.Repeat("▰", pace)) + terminal.Dim.Render(strings.Repeat("▱", 5-pace))
		}

		lines = append(lines, line)
	}

	return lines
}
