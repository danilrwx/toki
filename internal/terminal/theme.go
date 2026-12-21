// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/theme"
)

var (
	sgr      = regexp.MustCompile(`\x1b\[([0-9;]*)m`)
	ansiBase = [16]int{0, 8, 11, 10, 13, 14, 12, 5, 3, 8, 11, 10, 13, 14, 12, 7}
)

func colorSequence(color string, background bool) string {
	value, _ := strconv.ParseUint(strings.TrimPrefix(color, "#"), 16, 24)

	code := 38
	if background {
		code = 48
	}

	return fmt.Sprintf("\x1b[%d;2;%d;%d;%dm", code, value>>16, value>>8&255, value&255)
}

// ThemeBackground returns the Base16 code surface.
func ThemeBackground(p theme.Palette) string { return colorSequence(p[1], true) }

// Render maps terminal palette colors to Base16 and applies the theme's
// foreground and background. It preserves non-SGR controls and text.
func RenderTheme(p theme.Palette, screen string, width int, transparent bool) string {
	fg, bg := colorSequence(p[5], false), colorSequence(p[0], true)
	if transparent {
		bg = "\x1b[49m"
	}

	defaults := fg + bg
	screen = sgr.ReplaceAllStringFunc(screen, func(seq string) string {
		parts := strings.Split(seq[2:len(seq)-1], ";")

		var out strings.Builder

		for i := 0; i < len(parts); i++ {
			n, err := strconv.Atoi(parts[i])
			if parts[i] == "" {
				n, err = 0, nil
			}

			if err != nil {
				return seq
			}

			switch {
			case n == 0:
				out.WriteString("\x1b[0m" + defaults)
			case n == 39:
				out.WriteString(fg)
			case n == 49:
				out.WriteString(bg)
			case n >= 30 && n <= 37:
				out.WriteString(colorSequence(p[ansiBase[n-30]], false))
			case n >= 90 && n <= 97:
				out.WriteString(colorSequence(p[ansiBase[n-90+8]], false))
			case n >= 40 && n <= 47:
				out.WriteString(colorSequence(p[ansiBase[n-40]], true))
			case n >= 100 && n <= 107:
				out.WriteString(colorSequence(p[ansiBase[n-100+8]], true))
			case (n == 38 || n == 48) && i+2 < len(parts) && parts[i+1] == "5":
				idx, err := strconv.Atoi(parts[i+2])
				if err != nil {
					return seq
				}

				i += 2

				if idx >= 0 && idx < 16 {
					out.WriteString(colorSequence(p[ansiBase[idx]], n == 48))
				} else {
					fmt.Fprintf(&out, "\x1b[%d;5;%dm", n, idx)
				}
			case (n == 38 || n == 48) && i+4 < len(parts) && parts[i+1] == "2":
				fmt.Fprintf(&out, "\x1b[%d;2;%s;%s;%sm", n, parts[i+2], parts[i+3], parts[i+4])
				i += 4
			default:
				fmt.Fprintf(&out, "\x1b[%dm", n)
			}
		}

		return out.String()
	})

	lines := strings.Split(screen, "\n")
	for i, line := range lines {
		pad := max(0, width-ansi.StringWidth(line))
		lines[i] = defaults + line + strings.Repeat(" ", pad) + "\x1b[0m"
	}

	return strings.Join(lines, "\n")
}
