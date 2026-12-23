// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/theme"
)

// Surface holds resolved terminal cell dimensions, not byte offsets.
type Surface struct {
	Width, Left, Right, Pad int
	Top, Bottom             bool
	Marker, Bold            string
	fg, bg                  string
}

func surfaceColor(name string, p *theme.Palette, background bool) string {
	if name == "" {
		return ""
	}

	if index := slices.Index(theme.Colors, name); index > 0 {
		if p == nil {
			return ""
		}

		name = p[index-1]
		if name == "" {
			return ""
		}
	}

	return colorSequence(name, background)
}

func NewSurface(b theme.Block, width int, p *theme.Palette, shade bool, marker string) Surface {
	s := Surface{Width: width, Top: b.Rules == "top" || b.Rules == "both", Bottom: b.Rules == "bottom" || b.Rules == "both", Marker: marker, Bold: b.Bold, fg: surfaceColor(b.Text, p, false)}
	if shade {
		s.bg = surfaceColor(b.Fill, p, true)
		if s.bg == "" && p != nil {
			s.bg = ThemeBackground(*p)
		}

		if s.bg != "" {
			s.Left, s.Right, s.Pad = 2, 2, 1
		}
	}

	if b.Marker != "" {
		s.Marker = b.Marker
	}

	if s.Marker == "none" {
		s.Marker = ""
	}

	if b.X != nil {
		s.Left, s.Right = *b.X, *b.X
	}

	if b.Y != nil {
		s.Pad = *b.Y
	}

	if s.Marker != "" {
		s.Marker += " "
	}

	if ansi.StringWidth(s.Marker) > width-2 {
		s.Marker = ""
	}

	free := max(0, width-ansi.StringWidth(s.Marker)-2)
	s.Left = min(s.Left, free/2)
	s.Right = min(s.Right, free-s.Left)

	return s
}

func (s Surface) Prefix(i int) string {
	if i == 0 || s.Marker == "┃ " || s.Marker == "▎ " {
		return s.Marker
	}

	return strings.Repeat(" ", ansi.StringWidth(s.Marker))
}
func (s Surface) Inner() int { return max(1, s.Width-s.Left-s.Right-ansi.StringWidth(s.Marker)) }
func (s Surface) ExtraRows() int {
	n := 2 * s.Pad
	if s.Top {
		n++
	}

	if s.Bottom {
		n++
	}

	return n
}
func (s Surface) Rule() string { return Dim.Render(strings.Repeat("─", s.Width)) }
func (s Surface) Style(line string, i int) string {
	style := s.bg + s.fg
	end := ""

	if s.Bold == "all" || s.Bold == "first" && i == 0 {
		style += "\x1b[1m"
		end = "\x1b[22m"
	}

	if s.fg != "" {
		end += "\x1b[39m"
	}

	if s.bg != "" {
		line = strings.ReplaceAll(line, "\x1b[49m", "\x1b[49m"+s.bg)
	}

	if style != "" {
		line = style + strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+style) + end
	}

	if s.bg != "" {
		line += strings.Repeat(" ", max(0, s.Width-ansi.StringWidth(line))) + "\x1b[49m"
	}

	return line
}

// Frame accepts pre-wrapped lines, including any marker or textarea cursor.
func (s Surface) Frame(lines []string) string {
	out := make([]string, 0, len(lines)+s.ExtraRows())
	if s.Top {
		out = append(out, s.Rule())
	}

	blank := s.Style("", -1)
	for range s.Pad {
		out = append(out, blank)
	}

	left := strings.Repeat(" ", s.Left)
	for i, line := range lines {
		out = append(out, s.Style(left+line, i))
	}

	for range s.Pad {
		out = append(out, blank)
	}

	if s.Bottom {
		out = append(out, s.Rule())
	}

	return strings.Join(out, "\n")
}

func ColorSample(value string, p *theme.Palette) string {
	return surfaceColor(value, p, false) + "■\x1b[39m"
}
