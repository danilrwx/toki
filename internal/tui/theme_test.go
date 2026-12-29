// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"
)

func TestThemePreview(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.CodeBackground = true
	c.cfg.Paths.Themes = t.TempDir()
	key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }

	c.setInput("/theme")
	key(tea.KeyEnter)

	if c.themes == nil || c.menu[c.selected].value != "/theme ansi" {
		t.Fatal("expected active theme")
	}

	key(tea.KeyDown)

	if c.displayPalette() == nil || c.cfg.Palette != nil || c.codeBackground == nil || !strings.Contains(c.View(), "48;2;") {
		t.Fatal("missing live preview")
	}

	key(tea.KeyEsc)

	if c.displayPalette() != nil || c.codeBackground != nil || c.editor.Value() != "" {
		t.Fatal("preview not canceled")
	}

	data, err := os.ReadFile(c.cfg.Path)
	if err != nil || string(data) != "{}\n" {
		t.Fatal("preview wrote settings")
	}

	var custom strings.Builder
	for i := 0; i < 16; i++ {
		fmt.Fprintf(&custom, "base%02X: '%06x'\n", i, i)
	}

	if err := os.WriteFile(filepath.Join(c.cfg.Paths.Themes, "custom.yaml"), []byte(custom.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	c.setInput("/theme cust")

	if len(c.menu) != 1 || c.displayPalette() == nil {
		t.Fatal("custom theme missing")
	}

	key(tea.KeyEnter)

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.UI.Theme != "custom" || c.cfg.Palette == nil || c.themes != nil {
		t.Fatal("theme not saved", err)
	}

	c.setInput("/theme ansi")
	key(tea.KeyEnter)

	if c.cfg.Palette != nil || c.codeBackground != nil || c.cfg.UI.Theme != "ansi" {
		t.Fatal("cannot restore terminal colors")
	}
}

func TestThemeBackgroundToggle(t *testing.T) {
	c := testChat(t)
	c.cfg.Paths.Themes = t.TempDir()
	key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }

	c.setInput("/theme nord")
	key(tea.KeySpace)

	if c.codeBackground == nil || c.cfg.UI.CodeBackground {
		t.Fatal("expected temporary background")
	}

	key(tea.KeyEsc)

	if c.codeBackground != nil || c.cfg.UI.CodeBackground {
		t.Fatal("cancel kept background")
	}

	c.setInput("/theme nord")
	key(tea.KeySpace)
	key(tea.KeyEnter)

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !saved.UI.CodeBackground || saved.UI.Theme != "nord" || c.codeBackground == nil {
		t.Fatal("theme and background not saved", err)
	}

	c.setInput("/settings code_background")
	key(tea.KeyEnter)

	saved, err = c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.UI.CodeBackground || saved.UI.Theme != "nord" || c.codeBackground != nil {
		t.Fatal("settings toggle failed", err)
	}
}

func TestPromptBackground(t *testing.T) {
	c := testChat(t)
	c.cfg.Paths.Themes = t.TempDir()
	key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }

	const raw = "Привет\n界界界界界界界界界界"

	c.thread = append(c.thread, promptEntry(raw, 0))
	c.message("", "```go\nhello\n```")
	original := c.content
	c.setInput("/theme nord")
	key(tea.KeyTab)

	if c.promptBackground == nil || c.codeBackground != nil || !strings.Contains(c.content, "  › Привет") || c.thread[0].text != raw {
		t.Fatal(c.content)
	}

	key(tea.KeyEsc)

	if c.content != original || c.cfg.UI.PromptBackground {
		t.Fatal("preview not reverted")
	}

	c.setInput("/theme nord")
	key(tea.KeyTab)
	key(tea.KeyEnter)

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !saved.UI.PromptBackground || saved.UI.CodeBackground {
		t.Fatal(err, c.content)
	}

	c.Update(tea.WindowSizeMsg{Width: 20, Height: 20})
	rows := strings.Split(c.content, "\n")

	block := rows[:c.thread[1].row-1]
	for _, line := range block {
		if ansi.StringWidth(line) != c.view.Width || !strings.Contains(line, "\x1b[48;2;") {
			t.Fatal(line)
		}
	}

	if len(block) != 5 || strings.TrimSpace(ansi.Strip(block[0]+block[len(block)-1])) != "" || len(c.buttons) != 1 {
		t.Fatal(rows)
	}

	for row := range c.buttons {
		if !strings.Contains(rows[row], "Copy") {
			t.Fatal("misplaced copy button")
		}
	}

	c.setInput("/settings prompt_background")
	key(tea.KeyEnter)

	saved, err = c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || saved.UI.PromptBackground || c.promptBackground != nil || !strings.Contains(c.content, "┃ Привет") {
		t.Fatal(err, c.content)
	}
}

func TestInputAndTransparentBackground(t *testing.T) {
	c := testChat(t)
	c.cfg.Paths.Themes = t.TempDir()
	key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }

	c.setInput("/theme nord")
	key(tea.KeyShiftTab)

	if !c.shadeInput() || c.cfg.UI.InputBackground || !strings.Contains(ansi.Strip(c.editorView()), "  › /theme nord") {
		t.Fatal(c.editorView())
	}

	key(tea.KeyEsc)

	if c.shadeInput() {
		t.Fatal("preview persisted")
	}

	c.setInput("/theme nord")
	key(tea.KeyShiftTab)
	key(tea.KeyEnter)
	c.setInput("/settings transparent_background")
	key(tea.KeyEnter)

	saved, err := c.cfg.Paths.Inspect(c.cfg.Path)
	if err != nil || !saved.UI.TransparentBackground || !saved.UI.InputBackground || saved.UI.PromptBackground {
		t.Fatal(err, c.cfg.UI)
	}

	c.setInput("привет\nмир")
	key(tea.KeyLeft)
	c.Update(tea.WindowSizeMsg{Width: 32, Height: 18})

	rows := strings.Split(c.editorView(), "\n")
	if len(rows) != 4 || strings.Contains(c.View(), "48;2;46;52;64m") || !strings.Contains(c.View(), "48;2;59;66;82m") {
		t.Fatal(c.View())
	}

	for _, row := range rows {
		if ansi.StringWidth(row) != 32 {
			t.Fatal(row)
		}
	}

	c.Update(tea.WindowSizeMsg{Width: 32, Height: 8})

	if c.editorPadding() != 0 {
		t.Fatal("padding in small window")
	}

	c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!")})

	if c.editor.Value() != "привет\nми!р" {
		t.Fatal(c.editor.Value())
	}

	c.setInput("/settings input_background")
	key(tea.KeyEnter)

	if c.shadeInput() || !c.cfg.UI.TransparentBackground {
		t.Fatal(c.cfg.UI)
	}
}

func TestTransparencyPreservesShadedSurfaces(t *testing.T) {
	c := testChat(t)
	c.cfg.Paths.Themes = t.TempDir()
	key := func(k tea.KeyType) { c.Update(tea.KeyMsg{Type: k}) }

	c.setInput("/theme github-light")
	key(tea.KeySpace)
	key(tea.KeyTab)
	key(tea.KeyShiftTab)
	key(tea.KeyEnter)
	c.Update(tea.WindowSizeMsg{Width: 80, Height: 32})
	c.thread = append(c.thread, promptEntry("question", 0))
	c.message("", "answer\n\n```go\nreturn 42\n```")
	c.setInput("draft")
	opaque := c.View()
	c.setInput("/settings transparent_background")
	key(tea.KeyEnter)
	c.setInput("draft")
	transparent := c.View()

	const (
		base    = "\x1b[48;2;255;255;255m"
		surface = "\x1b[48;2;223;231;239m"
	)

	if !strings.Contains(opaque, base) || transparent != strings.ReplaceAll(opaque, base, "\x1b[49m") {
		t.Fatal("transparency should only replace the default background")
	}

	for _, label := range []string{"question", "return 42", "Copy", "draft"} {
		found := false

		for _, line := range strings.Split(transparent, "\n") {
			if strings.Contains(ansi.Strip(line), label) && strings.Contains(line, surface) {
				found = true
				break
			}
		}

		if !found {
			t.Errorf("missing shaded %s", label)
		}
	}
}

func TestANSISurfaceColors(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.InputBackground = true
	c.cfg.UI.PromptBackground = true
	c.cfg.UI.CodeBackground = true
	c.cfg.UI.Appearance.ReplyBackground = true
	c.applyAppearance()
	c.message(inputPrompt, "prompt")
	c.message("", "text\n\n```go\nhello\n```")
	c.Update(parseShade("ffff/ffff/ffff"))

	if c.displayPalette() != nil || !strings.Contains(c.editorView(), "48;2;240;240;240m") || strings.Count(c.content, "48;2;240;240;240m") < 3 {
		t.Fatal(c.content)
	}

	c.cfg.UI.Appearance.Input.Fill = "#010203"
	c.cfg.UI.Appearance.Code.Fill = "#030405"
	c.cfg.UI.Appearance.User.Fill = "#050607"
	c.ansiSurface = nil
	c.applyAppearance()

	if !strings.Contains(c.editorView(), "48;2;1;2;3m") || !strings.Contains(c.content, "48;2;3;4;5m") || !strings.Contains(c.content, "48;2;5;6;7m") {
		t.Fatal(c.content)
	}

	c.cfg.NoColor = true
	c.applyAppearance()

	if strings.Contains(c.View(), "\x1b[") {
		t.Fatal("color in plain view")
	}
}

func TestANSIReport(t *testing.T) {
	if parseShade("00/00/00") != "#242424" || parseShade("zz/00/00") != "" || envShade("0;15") != "#f0f0f0" {
		t.Fatal("unexpected color")
	}

	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	defer func() { _ = out.Close() }()

	var color surfaceColor

	r := shadeInput{File: in, report: func(v surfaceColor) { color = v }}

	var buf [64]byte

	for _, part := range []struct{ input, want string }{{"hi\x1b]11;rgb:ff/", "hi"}, {"ff/ff\x1b\\ok", "ok"}, {"\x1b[I\x1b]11;rgb:00/00/00\a\x1b", "\x1b[I\x1b"}} {
		if _, err := out.WriteString(part.input); err != nil {
			t.Fatal(err)
		}

		n, err := r.Read(buf[:])
		if err != nil || string(buf[:n]) != part.want {
			t.Fatal(n, err)
		}
	}

	if color != "#242424" {
		t.Fatal(color)
	}
}

func TestANSIShadeUpdatesMessageBackground(t *testing.T) {
	c := testChat(t)
	c.cfg.UI.PromptBackground = true
	c.message(inputPrompt, "prompt")
	c.Update(parseShade("eeee/eeee/eeee"))
	c.Update(parseShade("0000/0000/0000"))

	if !strings.Contains(c.content, "48;2;36;36;36m") || strings.Contains(c.content, "48;2;224;224;224m") {
		t.Fatalf("message retained light background: %q", c.content)
	}

	if got := shadeQuery(true); got != "\x1bPtmux;\x1b\x1b]11;?\a\x1b\\"+ansi.RequestBackgroundColor {
		t.Fatalf("tmux probe: %q", got)
	}
}

func TestSplitMouseReports(t *testing.T) {
	const report = "\x1b[<65;64;65M"
	for split := 1; split < len(report); split++ {
		in, out, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}

		r := shadeInput{File: in}

		if _, err := out.WriteString(report + report); err != nil {
			t.Fatal(err)
		}

		buf := make([]byte, len(report)+split)
		for range 2 {
			n, err := r.Read(buf)
			if err != nil || string(buf[:n]) != report {
				t.Fatalf("split %d: %q, %v", split, buf[:n], err)
			}
		}

		_ = out.Close()
		_ = in.Close()
	}
}

func TestMouseReaderPreservesEscapeAndPaste(t *testing.T) {
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close(); _ = out.Close() }()

	r := shadeInput{File: in}

	var buf [256]byte

	for _, text := range []string{"\x1b", "\x1b[200~[<65;64;65M\x1b[201~", "\x1b[<65;64;65M\x1b[<65;59;65M"} {
		if _, err := out.WriteString(text); err != nil {
			t.Fatal(err)
		}

		n, err := r.Read(buf[:])
		if err != nil || string(buf[:n]) != text {
			t.Fatalf("read %q, want %q: %v", buf[:n], text, err)
		}
	}
}

func TestEscapeBeforeCtrlO(t *testing.T) {
	for _, tc := range []struct {
		next         string
		keepTogether bool
	}{
		{"\x0f", false},
		{"\x0f\x0c/settings\r", false},
		{"M", false},
		{"[", false},
		{"[<65;64;65M", true},
		{"[200~paste\x1b[201~", true},
		{"[201~", true},
	} {
		t.Run(fmt.Sprintf("%q", tc.next), func(t *testing.T) {
			// Datagram boundaries force distinct reads with both keys already waiting.
			fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM, 0)
			if err != nil {
				t.Fatal(err)
			}

			in, out := os.NewFile(uintptr(fds[0]), "input"), os.NewFile(uintptr(fds[1]), "keys")
			defer func() { _ = in.Close(); _ = out.Close() }()

			for _, key := range []string{"\x1b", tc.next} {
				if _, err := out.WriteString(key); err != nil {
					t.Fatal(err)
				}
			}

			var escapes int

			r := shadeInput{File: in, escape: func() { escapes++ }}

			var buf [256]byte

			n, err := r.Read(buf[:])

			want, count := tc.next, 1
			if tc.keepTogether {
				want, count = "\x1b"+tc.next, 0
			}

			if err != nil || string(buf[:n]) != want || escapes != count {
				t.Fatalf("%d Escapes, read %q, want %d and %q: %v", escapes, buf[:n], count, want, err)
			}
		})
	}
}

func TestFragmentedBracketedPaste(t *testing.T) {
	for _, parts := range [][]string{
		{"\x1b", "[20", "0~text\x1b[201~"},
		{"\x1b[200~text", "\x1b", "[20", "1~"},
		{"\x1b[200~a", "\x1b", "b\x1b[201~"},
		{"\x1b[200~a\x1b", "[201~"},
		{"\x1b", "[", "2", "0", "0", "~a", "\x1b", "[", "2", "0", "1", "~"},
	} {
		t.Run(fmt.Sprintf("%q", parts), func(t *testing.T) {
			fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM, 0)
			if err != nil {
				t.Fatal(err)
			}

			in, out := os.NewFile(uintptr(fds[0]), "input"), os.NewFile(uintptr(fds[1]), "keys")
			defer func() { _ = in.Close(); _ = out.Close() }()

			for _, part := range append(parts, "\x1b", "\x0f") {
				if _, err := out.WriteString(part); err != nil {
					t.Fatal(err)
				}
			}

			var got strings.Builder

			r := shadeInput{File: in, escape: func() { got.WriteString("<Esc>") }}

			var buf [256]byte
			for {
				n, err := r.Read(buf[:])
				if err != nil || n == 0 {
					t.Fatal(n, err)
				}

				if got.Len() == 0 && !strings.HasPrefix(string(buf[:n]), "\x1b[200~") {
					t.Fatalf("fragmented opening marker: %q", buf[:n])
				}

				got.Write(buf[:n])

				if buf[n-1] == '\x0f' {
					break
				}
			}

			if want := strings.Join(parts, "") + "<Esc>\x0f"; got.String() != want {
				t.Fatalf("got %q, want %q", got.String(), want)
			}
		})
	}
}
