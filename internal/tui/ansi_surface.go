// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/theme"
)

type surfaceColor string

// Shift the background slightly without changing the terminal foreground.
func shadeRGB(r, g, b int) surfaceColor {
	target := 255
	if 299*r+587*g+114*b >= 128000 {
		target = 0
	}

	mix := func(n int) int { return (94*n + 6*target + 50) / 100 }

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
	pending []byte
	report  func(surfaceColor)
}

func (r *shadeInput) Read(buf []byte) (int, error) {
	n, err := r.File.Read(buf)
	if r.report == nil || n == 0 {
		return n, err
	}

	data := buf[:n]

	const prefix = "\x1b]11;rgb:"

	if r.pending == nil {
		start := bytes.Index(data, []byte("\x1b]"))
		if start < 0 {
			return n, err
		}

		r.pending = append(r.pending, data[start:]...)
		data = data[:start]
	} else {
		r.pending = append(r.pending, data...)
		data = data[:0]
	}

	if len(r.pending) < len(prefix) && strings.HasPrefix(prefix, string(r.pending)) {
		return len(data), err
	}

	end := bytes.IndexAny(r.pending, "\a\\")
	if bytes.HasPrefix(r.pending, []byte(prefix)) {
		if end < 0 && len(r.pending) < 32 {
			return len(data), err
		}

		if end >= len(prefix) {
			color := parseShade(strings.TrimSuffix(string(r.pending[len(prefix):end]), "\x1b"))
			if color != "" {
				r.report(color)
			}

			r.report = nil
			r.pending = r.pending[end+1:]
		}
	}

	size := len(data) + copy(buf[len(data):], r.pending)
	r.pending = nil

	return size, err
}

func (c *chat) surfacePalette() *theme.Palette {
	if p := c.displayPalette(); p != nil {
		return p
	}

	return c.ansiSurface
}
