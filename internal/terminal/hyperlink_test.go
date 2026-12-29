// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/theme"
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

func TestReplyLinkDestinationVisibility(t *testing.T) {
	raw := "[Example](https://example.test/a)"

	for _, tc := range []struct {
		name        string
		appearance  theme.Appearance
		wantAddress bool
		wantLink    bool
	}{
		{name: "enabled", wantLink: true},
		{name: "show address", appearance: theme.Appearance{ShowLinkURL: true}, wantAddress: true, wantLink: true},
		{name: "plain link", appearance: theme.Appearance{PlainLinks: true}, wantLink: true},
		{name: "plain and show address", appearance: theme.Appearance{PlainLinks: true, ShowLinkURL: true}, wantAddress: true, wantLink: true},
		{name: "disabled", appearance: theme.Appearance{DisableHyperlinks: true}, wantAddress: true},
		{name: "monochrome", appearance: theme.Appearance{Monochrome: true}, wantAddress: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, _, _ := LayoutStyledReply(raw, 80, nil, false, tc.appearance)

			plain := ansi.Strip(out)
			if strings.Contains(plain, "https://example.test/a") != tc.wantAddress {
				t.Fatalf("unexpected visible output: %q", plain)
			}

			if strings.Contains(out, "\x1b]8;;") != tc.wantLink {
				t.Fatalf("unexpected hyperlink: %q", out)
			}
		})
	}

	out, _ := LayoutReply("[file](file:///tmp/example)", 80)
	if !strings.Contains(ansi.Strip(out), "file:///tmp/example") {
		t.Fatalf("non-web URL lost: %q", out)
	}
}

func TestLinkColor(t *testing.T) {
	if Link.GetForeground() != lipgloss.ANSIColor(4) {
		t.Fatalf("link color = %v, want terminal blue", Link.GetForeground())
	}
}

func TestPlainLinkStyle(t *testing.T) {
	d := document{plainLinks: true}
	if got := d.linkStyle("example"); got != "example" {
		t.Fatalf("plain link has styling: %q", got)
	}
}
