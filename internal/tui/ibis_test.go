// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func ibisChat(t *testing.T) (*chat, context.Context) {
	t.Helper()
	c := testChat(t)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	c.operation, c.cancel = answering, cancel
	c.cfg.Paths.Config = c.workspace.Root

	return c, ctx
}

func TestIbisShortcutAndEscape(t *testing.T) {
	c, ctx := ibisChat(t)
	if !strings.Contains(ansi.Strip(c.View()), "↓ Toki") {
		t.Fatal("default shortcut not shown")
	}

	c.setInput("draft\ntext")
	c.Update(tea.KeyMsg{Type: tea.KeyDown})

	if c.ibis != nil || c.editor.Value() != "draft\ntext" {
		t.Fatal("shortcut stole draft navigation")
	}

	c.images = []string{"fixture"}
	c.stashDraft()
	c.setInput("/ibis")
	c.submitCommand(c.editor.Value())

	if c.ibis == nil || !strings.Contains(ansi.Strip(c.View()), "Score 00 · Best 00") {
		t.Fatal("slash command did not open the game")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" ")})

	if c.ibis.jump != 1 {
		t.Fatal("space did not jump")
	}

	c.ibis.score = 3
	c.Update(tea.KeyMsg{Type: tea.KeyEsc})

	if c.ibis != nil || ctx.Err() != nil || c.editor.Value() != "draft\ntext" || len(c.images) != 1 || c.images[0] != "fixture" || !strings.Contains(ansi.Strip(c.View()), "Run ended · Score 3 · Best 3 · New best!") {
		t.Fatal("escape did not preserve the agent, draft or result")
	}

	if c.cfg.IbisBest() != 3 {
		t.Fatal("lost personal best")
	}
}

func TestIbisAgentFinishedDrainsAndReturns(t *testing.T) {
	c, _ := ibisChat(t)
	c.Update(tea.KeyMsg{Type: tea.KeyDown})

	r := c.ibis
	if r == nil {
		t.Fatal("down did not open the game")
	}

	r.bugs = []int{1}
	r.score = 2
	r.next = 1

	c.Update(result{answer: "Agent reply"})

	if c.ibis != r || !r.draining || !strings.Contains(ansi.Strip(c.View()), "Reply ready") {
		t.Fatal("agent completion stopped the run before the last bug")
	}

	for range 6 {
		c.Update(ibisTick{r})
	}

	if c.ibis != nil || r.next != 1 || !strings.Contains(ansi.Strip(c.View()), "Run complete · Score 2") || !strings.Contains(ansi.Strip(c.View()), "Agent reply") {
		t.Fatal("run did not drain or chat did not return")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("next")})

	if c.editor.Value() != "next" {
		t.Fatal("editor did not regain input")
	}
}

func TestIbisCollisionAndStaleTicks(t *testing.T) {
	c, ctx := ibisChat(t)
	c.Update(tea.KeyMsg{Type: tea.KeyDown})
	r := c.ibis
	r.bugs = []int{ibisLeft + 7}
	c.Update(ibisTick{r})
	c.Update(ibisTick{r})

	if c.ibis != nil || ctx.Err() != nil || !strings.Contains(ansi.Strip(c.View()), "Game over · Score 0") {
		t.Fatal("collision did not return to chat immediately")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyDown})
	c.Update(ibisTick{r})

	if c.ibis == nil || c.ibis.step != 0 {
		t.Fatal("old timer advanced the new game")
	}

	c.Update(tea.WindowSizeMsg{Width: 20, Height: 10})
	c.Update(ibisTick{c.ibis})

	if c.ibis == nil || c.ibis.step != 0 || c.ibis.timerPending {
		t.Fatal("game did not pause on a narrow terminal")
	}

	c.Update(tea.WindowSizeMsg{Width: 48, Height: 16})

	lines := strings.Split(c.View(), "\n")
	if !c.ibis.timerPending || len(lines) != 16 {
		t.Fatal("game did not resume and fit on resize")
	}

	for _, line := range lines {
		if ansi.StringWidth(line) > 48 {
			t.Fatal("game exceeds viewport", line)
		}
	}
}

func TestIbisJumpScores(t *testing.T) {
	for _, step := range []int{0, ibisRampTicks} {
		r := ibisRun{bugs: []int{ibisLeft + 9}, step: step, next: 30, jump: 1}

		duration := len(ibisJump) * ibisJumpFrameTicks
		for range duration {
			if r.jump == 0 {
				t.Fatal("jump ended early at step", r.step)
			}

			if out := r.advance(); out != ibisContinue {
				t.Fatal(out)
			}
		}

		if r.score != 1 || r.jump != 0 {
			t.Fatal("jump did not clear the bug or score exactly once at step", r.step)
		}
	}
}

func TestIbisShortcutSetting(t *testing.T) {
	c := testChat(t)
	c.setInput("/settings ibis")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.IbisShortcutEnabled() || c.cfg.IbisShortcutEnabled() {
		t.Fatal("shortcut setting was not saved", err)
	}

	run, _ := ibisChat(t)
	run.cfg.UI.IbisShortcut = saved.UI.IbisShortcut
	run.Update(tea.KeyMsg{Type: tea.KeyDown})

	if run.ibis != nil || strings.Contains(ansi.Strip(run.View()), "↓ Toki") {
		t.Fatal("disabled shortcut was active")
	}

	run.setInput("/ibis")
	run.submitCommand(run.editor.Value())

	if run.ibis == nil {
		t.Fatal("disabled shortcut hid slash command")
	}
}

func TestIbisInlineKeepsChatAndDraftInView(t *testing.T) {
	c, _ := ibisChat(t)
	c.view.MouseWheelEnabled = true
	c.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	c.add("First chat message")

	for range 24 {
		c.add("Earlier reply")
	}

	c.add("Latest chat message")
	c.setInput("Unsent draft")
	c.stashDraft()
	c.setInput("/ibis")
	c.Update(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(tea.KeyMsg{Type: tea.KeyCtrlEnd})

	screen := ansi.Strip(c.View())

	reply, game, draft := strings.Index(screen, "Latest chat message"), strings.Index(screen, "Toki · Score"), strings.Index(screen, "Unsent draft")
	if c.ibis == nil || reply < 0 || game <= reply || draft <= game || strings.Count(screen, "\n") != 19 {
		t.Fatal(screen)
	}

	bottom := c.view.YOffset
	c.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})

	if c.ibis == nil || c.view.YOffset >= bottom {
		t.Fatal("could not scroll the chat with the mouse")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlHome})

	if !strings.Contains(ansi.Strip(c.View()), "First chat message") {
		t.Fatal("earlier history became inaccessible")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyCtrlEnd})
	c.add("New output during the run")

	if !strings.Contains(ansi.Strip(c.View()), "New output during the run") {
		t.Fatal("chat stopped updating")
	}
}

func TestIbisTrackAcceleratesAndKeepsTimeBetweenBugs(t *testing.T) {
	slow := ibisRun{bugs: []int{ibisTrack}, next: 30}
	fast := ibisRun{bugs: []int{ibisTrack}, next: 30, step: ibisRampTicks}
	start := slow.speed()

	slow.score = 100
	if slow.speed() != start {
		t.Fatal("score changed the speed")
	}

	for range 29 {
		slow.advance()
		fast.advance()
	}

	if len(slow.bugs) != 1 || len(fast.bugs) != 1 {
		t.Fatal("bug spawned early")
	}

	slow.advance()
	fast.advance()

	if len(slow.bugs) != 2 || len(fast.bugs) != 2 {
		t.Fatal("spawn interval changed with speed")
	}

	if fast.bugs[1]-fast.bugs[0] <= slow.bugs[1]-slow.bugs[0] {
		t.Fatal("the faster track did not leave more space between bugs")
	}

	slow.step = ibisRampTicks / 2
	if middle := slow.speed(); middle <= start || middle >= fast.speed() || fast.speed() != ibisCell {
		t.Fatal("speed did not ramp up to its cap")
	}
}

func TestIbisSceneFitsAndKeepsContrastWithoutColor(t *testing.T) {
	c, _ := ibisChat(t)
	c.appearance.Monochrome = true
	c.Update(tea.KeyMsg{Type: tea.KeyDown})
	r := c.ibis
	r.bugs = []int{25}

	wide := c.View()
	if wide != ansi.Strip(wide) || !strings.Contains(wide, "Pace ▰▱▱▱▱") || !strings.Contains(wide, ibisBugs[0]) || !strings.Contains(wide, "⢲⣶⣦⡀") {
		t.Fatal(wide)
	}

	r.step = ibisRampTicks
	r.distance = 6

	fast := c.View()
	if !strings.Contains(fast, "Pace ▰▰▰▰▰") || !strings.Contains(fast, ibisBugs[r.step/3%len(ibisBugs)]) {
		t.Fatal(fast)
	}

	c.Update(tea.WindowSizeMsg{Width: 48, Height: 16})

	r.draining = true

	narrow := c.View()
	if strings.Contains(narrow, "Pace") || !strings.Contains(narrow, "✓ Reply ready · Score 00 · Best 00") || !strings.Contains(narrow, "Space   Esc") {
		t.Fatal(narrow)
	}

	for _, line := range strings.Split(narrow, "\n") {
		if ansi.StringWidth(line) > 48 {
			t.Fatal("scene exceeds viewport", line)
		}
	}
}
