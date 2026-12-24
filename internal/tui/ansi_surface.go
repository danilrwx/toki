// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/theme"
)

type surfaceColor string

// Shift the background slightly without changing the terminal foreground.
func shadeRGB(r, g, b int) surfaceColor {
	target, strength := 255, 14
	if 299*r+587*g+114*b >= 128000 {
		target, strength = 0, 6
	}

	mix := func(n int) int { return ((100-strength)*n + strength*target + 50) / 100 }

	return surfaceColor(fmt.Sprintf("#%02x%02x%02x", mix(r), mix(g), mix(b)))
}

func envShade(value string) surfaceColor {
	_, bg, ok := strings.Cut(value, ";")
	if !ok {
		return ""
	}

	n, err := strconv.ParseUint(bg[strings.LastIndexByte(bg, ';')+1:], 10, 8)
	if err != nil {
		return ""
	}

	r, g, b, _ := ansi.IndexedColor(n).RGBA()

	return shadeRGB(int(r>>8), int(g>>8), int(b>>8))
}

func parseShade(s string) surfaceColor {
	parts := strings.Split(s, "/")
	if len(parts) != 3 {
		return ""
	}

	var rgb [3]int

	for i, part := range parts {
		if len(part) < 1 || len(part) > 4 {
			return ""
		}

		n, err := strconv.ParseUint(part, 16, 16)
		if err != nil {
			return ""
		}

		rgb[i] = int(n) * 255 / ((1 << (4 * len(part))) - 1)
	}

	return shadeRGB(rgb[0], rgb[1], rgb[2])
}

// Keep a single reader for the TTY. A color report can share a read with keys.
type shadeInput struct {
	*os.File
	pending, ready []byte
	report         func(surfaceColor)
}

func (r *shadeInput) Read(buf []byte) (int, error) {
	if len(r.ready) > 0 {
		n := copy(buf, r.ready)
		r.ready = r.ready[n:]

		return n, nil
	}

	n, err := r.File.Read(buf)
	if r.report == nil || n == 0 {
		return n, err
	}

	const prefix = "\x1b]11;rgb:"

	data := append(r.pending, buf[:n]...)
	r.pending = nil

	for len(data) > 0 {
		i := bytes.Index(data, []byte("\x1b]11;"))
		if i < 0 {
			r.ready = append(r.ready, data...)
			break
		}

		r.ready = append(r.ready, data[:i]...)
		data = data[i:]

		end := bytes.IndexAny(data, "\a\\")
		if end < 0 && len(data) < 32 && (strings.HasPrefix(prefix, string(data)) || bytes.HasPrefix(data, []byte(prefix))) {
			r.pending = bytes.Clone(data)
			break
		}

		if end >= len(prefix) && bytes.HasPrefix(data, []byte(prefix)) {
			if color := parseShade(strings.TrimSuffix(string(data[len(prefix):end]), "\x1b")); color != "" {
				r.report(color)

				data = data[end+1:]

				continue
			}
		}

		r.ready = append(r.ready, data[0])
		data = data[1:]
	}

	n = copy(buf, r.ready)
	r.ready = r.ready[n:]

	return n, err
}

type shadeRefresh struct{}

func shadeQuery(tmux bool) string {
	if tmux {
		return ansi.TmuxPassthrough(ansi.RequestBackgroundColor) + ansi.RequestBackgroundColor
	}

	return ansi.RequestBackgroundColor
}

func (c *chat) requestShade() tea.Cmd {
	if !c.probeShade {
		return nil
	}

	return func() tea.Msg {
		// tmux answers from its cache. Ask the outer terminal to refresh
		// that cache, then query the pane again. The first query also works
		// when passthrough is disabled.
		_, _ = io.WriteString(c.terminal, shadeQuery(c.notices.tmux))
		if c.notices.tmux {
			return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return shadeRefresh{} })()
		}

		return nil
	}
}

func (c *chat) refreshShade() tea.Cmd {
	return func() tea.Msg {
		_, _ = io.WriteString(c.terminal, ansi.RequestBackgroundColor)

		return nil
	}
}

func (c *chat) surfacePalette() *theme.Palette {
	if p := c.displayPalette(); p != nil {
		return p
	}

	return c.ansiSurface
}
