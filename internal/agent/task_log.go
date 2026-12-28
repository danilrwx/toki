// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"os"
	"strings"
	"unicode/utf8"
)

const (
	taskTail    = 1 << 20
	taskArchive = 100 << 20
	taskPage    = 4 << 10
	taskMaxPage = 32 << 10
)

// Both rings use absolute byte positions. Only bytes leaving the memory
// ring go to disk. The owning Tasks lock protects writes, reads and close.
type taskLog struct {
	dir   string
	tail  []byte
	total int64
	file  *os.File
}

func (l *taskLog) close() {
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}

	l.dir = ""
}

func (l *taskLog) spill(p []byte, at int64) {
	if l.dir == "" {
		return
	}

	if l.file == nil {
		f, err := os.CreateTemp(l.dir, ".job-*")
		// Unlink immediately: no path in tool output, no leftovers on a crash.
		if err != nil || os.Remove(f.Name()) != nil {
			if f != nil {
				_ = f.Close()
			}

			l.dir = ""

			return
		}

		l.file = f
	}

	for len(p) > 0 {
		pos := at % taskArchive

		n := min(len(p), taskArchive-int(pos))
		if wrote, err := l.file.WriteAt(p[:n], pos); err != nil || wrote != n {
			l.close()
			return
		}

		at += int64(n)
		p = p[n:]
	}
}

func (l *taskLog) append(p []byte) {
	if len(l.tail) < taskTail {
		n := min(len(p), taskTail-len(l.tail))
		l.tail = append(l.tail, p[:n]...)
		l.total += int64(n)
		p = p[n:]
	}

	for len(p) > 0 {
		pos := int(l.total % taskTail)
		n := min(len(p), taskTail-pos)
		l.spill(l.tail[pos:pos+n], l.total-taskTail)
		copy(l.tail[pos:], p[:n])
		p = p[n:]
		l.total += int64(n)
	}
}

func (l *taskLog) size() int64 {
	if l.file != nil {
		return min(l.total, taskArchive+taskTail)
	}

	return int64(len(l.tail))
}

// offset counts bytes backwards from the newest byte, before filtering.
func (l *taskLog) read(offset int64, limit int) ([]byte, bool) {
	if offset < 0 || offset > l.size() {
		return nil, false
	}

	n := min(l.size()-offset, int64(limit))
	out := make([]byte, n)
	at := l.total - offset - n

	dst := out
	for len(dst) > 0 && at < l.total-taskTail {
		pos := at % taskArchive

		count := min(int64(len(dst)), taskArchive-pos, l.total-taskTail-at)
		if _, err := l.file.ReadAt(dst[:count], pos); err != nil {
			return nil, false
		}

		at += count
		dst = dst[count:]
	}

	if len(dst) > 0 {
		k := copy(dst, l.tail[at%taskTail:])
		copy(dst[k:], l.tail)
	}

	return out, true
}

// Copy a bounded window under the task lock. Scan filtered pages after
// unlocking so matching a MiB of logs does not block other jobs.
type logSnapshot struct {
	raw           []byte
	window, after int
}

func (l *taskLog) snapshot(offset int64, filter bool) logSnapshot {
	if offset < 0 || offset > l.size() {
		return logSnapshot{}
	}

	window := taskMaxPage
	if filter {
		window = taskTail
	}
	// Check both sides of page boundaries for credential markers.
	after := int(min(offset, 512))

	raw, ok := l.read(offset-int64(after), window+512+after)
	if !ok {
		return logSnapshot{}
	}

	return logSnapshot{raw: raw, window: window, after: after}
}

func (s logSnapshot) page(limit int, match string) (string, bool) {
	raw := s.raw
	if raw == nil {
		return "Output unavailable at this offset.", false
	}

	if credential.Match(raw) {
		return "Possible secret. Output withheld.", false
	}

	raw = raw[:len(raw)-s.after]
	text := strings.ToValidUTF8(string(raw[max(0, len(raw)-s.window):]), "�")

	if match != "" {
		var filtered strings.Builder

		for line := range strings.SplitAfterSeq(text, "\n") {
			if strings.Contains(line, match) {
				filtered.WriteString(line)
			}
		}

		text = filtered.String()
	}

	text = text[max(0, len(text)-limit):]
	for len(text) > 0 && !utf8.RuneStart(text[0]) {
		text = text[1:]
	}

	return text, true
}
