// Copyright 2026 Toki contributors
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// The first two colors are the background and text. The rest correspond to
// ANSI slots 1 through 6 used by the UI and syntax highlighter.
var themes = map[string]palette{
	"gruvbox-dark-hard": newPalette(0x1d2021, 0xebdbb2, 0xfb4934, 0xb8bb26, 0xfabd2f, 0x83a598, 0xd3869b, 0x8ec07c),
	"gruvbox-dark":      newPalette(0x282828, 0xebdbb2, 0xfb4934, 0xb8bb26, 0xfabd2f, 0x83a598, 0xd3869b, 0x8ec07c),
	"gruvbox-light":     newPalette(0xfbf1c7, 0x3c3836, 0x9d0006, 0x79740e, 0xb57614, 0x076678, 0x8f3f71, 0x427b58),
	"catppuccin-mocha":  newPalette(0x1e1e2e, 0xcdd6f4, 0xf38ba8, 0xa6e3a1, 0xf9e2af, 0x89b4fa, 0xf5c2e7, 0x94e2d5),
	"tokyo-night":       newPalette(0x1a1b26, 0xc0caf5, 0xf7768e, 0x9ece6a, 0xe0af68, 0x7aa2f7, 0xbb9af7, 0x7dcfff),
	"nord":              newPalette(0x2e3440, 0xd8dee9, 0xbf616a, 0xa3be8c, 0xebcb8b, 0x81a1c1, 0xb48ead, 0x88c0d0),
	"dracula":           newPalette(0x282a36, 0xf8f8f2, 0xff5555, 0x50fa7b, 0xf1fa8c, 0xbd93f9, 0xff79c6, 0x8be9fd),
}

type palette struct {
	base   string
	colors *strings.Replacer
}

func newPalette(bg, fg int, slots ...int) palette {
	rgb := func(c int) string { return fmt.Sprintf("2;%d;%d;%d", c>>16, c>>8&255, c&255) }
	base := "\x1b[48;" + rgb(bg) + ";38;" + rgb(fg) + "m"
	pairs := []string{"\x1b[0m", "\x1b[0m" + base, "\x1b[m", "\x1b[m" + base, "\x1b[39m", base}

	for i, color := range slots {
		for _, prefix := range []string{"\x1b[", "\x1b[1;"} {
			pairs = append(pairs, fmt.Sprintf("%s%dm", prefix, 31+i), prefix+"38;"+rgb(color)+"m")
		}
	}

	return palette{base, strings.NewReplacer(pairs...)}
}

// ApplyTheme colors the visible frame, including cached transcript rows.
// Each line stands alone because Bubble Tea can redraw individual lines.
func ApplyTheme(screen, name string, width int) string {
	p, ok := themes[name]
	if !ok {
		return screen
	}

	lines := strings.Split(screen, "\n")
	for i, line := range lines {
		padding := strings.Repeat(" ", max(0, width-ansi.StringWidth(line)))
		lines[i] = p.base + p.colors.Replace(line) + padding + "\x1b[0m"
	}

	return strings.Join(lines, "\n")
}
