// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/theme"
	"golang.org/x/sys/unix"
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
	eventTail      []byte
	inPaste        bool
	pasteMatch     int
	report         func(surfaceColor)
	escape         func()
}

// Bubble Tea treats a short read as an event boundary. Never hand it half
// an SGR mouse report when more input is arriving. Bound the wait so a lone
// Escape still works, and keep the descriptor visible to the cancel reader.
func (r *shadeInput) readEvents(buf []byte) (int, error) {
	n := copy(buf, r.eventTail)

	r.eventTail = r.eventTail[n:]
	loneEscape := n == 1 && r.escape != nil

	for n < len(buf) {
		size, err := r.File.Read(buf[n:])

		n += size
		if err != nil || size == 0 {
			return n, err
		}

		i := bytes.LastIndexByte(buf[:n], '\x1b')
		if i < 0 || !partialReport(buf[i:n]) || i == 0 && n == len(buf) {
			break
		}

		if n == 1 {
			if r.escape == nil {
				break
			}

			loneEscape = true
		}

		fds := []unix.PollFd{{Fd: int32(r.Fd()), Events: unix.POLLIN}}
		// If polling is unavailable, pass through the bytes already read.
		if ready, _ := unix.Poll(fds, 10); ready <= 0 || fds[0].Revents&unix.POLLIN == 0 {
			break
		}

		if i > 0 {
			r.eventTail = bytes.Clone(buf[i:n])
			n = i

			break
		}
	}

	// An isolated Escape in the previous read is not an Alt modifier.
	// Deliver it first and leave the new bytes for Bubble Tea. Stashing
	// them until the next Read would stall behind the TTY readiness poll.
	if loneEscape && !r.inPaste && n > 1 && !mouseOrPaste.Match(buf[:n]) {
		r.escape()

		n = copy(buf, buf[1:n])
	}

	r.trackPaste(buf[:n])

	return n, nil
}

const (
	pasteOpen  = "\x1b[200~"
	pasteClose = "\x1b[201~"
)

// Inside a paste, Escape is data, not a key. Track delimiters across
// reads, including a closing marker split beyond the lookahead timeout.
func (r *shadeInput) trackPaste(data []byte) {
	for _, b := range data {
		marker := pasteOpen
		if r.inPaste {
			marker = pasteClose
		}

		switch {
		case b == '\x1b':
			r.pasteMatch = 1
		case b != marker[r.pasteMatch]:
			r.pasteMatch = 0
		default:
			r.pasteMatch++
			if r.pasteMatch == len(marker) {
				r.inPaste = !r.inPaste
				r.pasteMatch = 0
			}
		}
	}
}

// Keep complete SGR reports and bracketed paste delimiters intact.
var mouseOrPaste = regexp.MustCompile(`^\x1b\[(<[0-9]+;[0-9]+;[0-9]+[Mm]|20[01]~)`)

func partialReport(data []byte) bool {
	if len(data) < len(pasteOpen) && (strings.HasPrefix(pasteOpen, string(data)) || strings.HasPrefix(pasteClose, string(data))) {
		return true
	}

	const prefix = "\x1b[<"

	if len(data) > 32 || !bytes.HasPrefix(data, []byte(prefix)) {
		return false
	}

	for _, b := range data[len(prefix):] {
		if b != ';' && (b < '0' || b > '9') {
			return false
		}
	}

	return true
}

func (r *shadeInput) Read(buf []byte) (int, error) {
	if len(r.ready) > 0 {
		n := copy(buf, r.ready)
		r.ready = r.ready[n:]

		return n, nil
	}

	n, err := r.readEvents(buf)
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
