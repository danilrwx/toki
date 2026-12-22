// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestReplyHyperlinks(t *testing.T) {
	const open = "\x1b]8;;https://example.test/a\x1b\\"

	const close = "\x1b]8;;\x1b\\"

	for _, raw := range []string{"[long label here](https://example.test/a)", "<https://example.test/a>"} {
		view, _ := LayoutReply(raw, 8)
		if !strings.Contains(view, open) {
			t.Fatalf("missing link: %q", view)
		}

		for _, line := range strings.Split(view, "\n") {
			if strings.Count(line, open) != strings.Count(line, close) {
				t.Fatalf("unbalanced row: %q", line)
			}

			if ansi.StringWidth(line) > 8 {
				t.Fatalf("wide row: %q", line)
			}
		}
	}

	for _, raw := range []string{"[bad](javascript:alert)", "[bad](file:///etc/passwd)", "[bad](https://user@example.test/)", "[bad](https://example.test/&#27;bad)"} {
		view, _ := LayoutReply(raw, 80)
		if strings.Contains(view, "\x1b]8;;") {
			t.Fatalf("unsafe link: %q", view)
		}
	}
}
