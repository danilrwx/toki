// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package gallery

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const demoHeight = 29

func normalizeTimes(raw string) string {
	raw = toolTime.ReplaceAllStringFunc(raw, func(s string) string {
		style := toolTime.FindStringSubmatch(s)[1]
		return strings.Repeat(" ", max(0, len(s)-len(style)-5)) + style + "<0.1s"
	})
	raw = elapsed.ReplaceAllString(raw, "1s$1")
	raw = age.ReplaceAllString(raw, "3s ago")
	raw = next.ReplaceAllStringFunc(raw, func(s string) string { return fmt.Sprintf("%-*s", len(s), "next in 3m57s") })
	raw = working.ReplaceAllString(raw, "✦ Brewing matcha…")
	return activityTime.ReplaceAllString(raw, "(1s)")
}

// Replay real tmux frames at fixed times. This makes the demo reproducible
// without recording keystrokes or depending on the speed of the mock server.
func renderCast(t *testing.T, frames map[string]frame) []byte {
	t.Helper()

	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	write := func(v any) {
		t.Helper()
		if err := enc.Encode(v); err != nil {
			t.Fatal(err)
		}
	}

	width := frames["ready"].columns
	write(map[string]any{"version": 2, "width": width, "height": demoHeight, "title": "Toki: fix and test a retry limit"})

	for _, shot := range []struct {
		at   int
		name string
	}{{0, "ready"}, {1, "draft"}, {4, "reply"}, {8, "chat"}} {
		f := frames[shot.name]
		if width == 0 || f.columns != width || strings.Count(f.raw, "\n") != demoHeight {
			t.Fatalf("unexpected dimensions for %s: %d×%d", shot.name, f.columns, strings.Count(f.raw, "\n"))
		}

		raw := ansi.ReplaceAllStringFunc(normalizeTimes(f.raw), func(sgr string) string {
			codes := strings.Split(sgr[2:len(sgr)-1], ";")
			var keep []string
			for _, code := range codes {
				if code != "7" { // Omit the blinking editor cursor.
					keep = append(keep, code)
				}
			}
			if len(keep) == 0 {
				return ""
			}
			return "\x1b[" + strings.Join(keep, ";") + "m"
		})
		// Omit the last newline so a full frame does not scroll the terminal.
		write([3]any{shot.at, "o", "\x1b[0m\x1b[2J\x1b[H" + strings.ReplaceAll(strings.TrimSuffix(raw, "\n"), "\n", "\r\n")})
	}

	write([3]any{14, "o", "\x1b[0m"})

	return out.Bytes()
}
