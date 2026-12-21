// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/theme"
)

func TestRenderPreservesTextAndMapsSGR(t *testing.T) {
	p, err := theme.Load(t.TempDir(), "github-dark")
	if err != nil {
		t.Fatal(err)
	}

	input := "a\x1b[31mred\x1b[0m\n\x1b[38;5;6mcyan\x1b[39m!"

	out := RenderTheme(*p, input, 0, false)
	if ansi.Strip(out) != ansi.Strip(input) {
		t.Fatalf("text changed: %q", out)
	}

	if !strings.Contains(out, colorSequence(p[8], false)) || !strings.Contains(out, colorSequence(p[12], false)) {
		t.Fatalf("colors not mapped: %q", out)
	}

	if !strings.Contains(out, colorSequence(p[0], true)) {
		t.Fatal("missing theme background")
	}
}

func TestRenderRetainsCodeBackgroundAcrossResets(t *testing.T) {
	p, err := theme.Load(t.TempDir(), "gruvbox-dark")
	if err != nil {
		t.Fatal(err)
	}

	input := ThemeBackground(*p) + "a\x1b[0m" + ThemeBackground(*p) + "b\x1b[49m"

	out := RenderTheme(*p, input, 2, false)
	if strings.Count(out, ThemeBackground(*p)) != 2 {
		t.Fatalf("lost code background: %q", out)
	}

	if ansi.Strip(out) != "ab" {
		t.Fatalf("changed text: %q", out)
	}
}

func TestTransparentTheme(t *testing.T) {
	p, err := theme.Load(t.TempDir(), "nord")
	if err != nil {
		t.Fatal(err)
	}

	out := RenderTheme(*p, "a\x1b[0m"+ThemeBackground(*p)+"b\x1b[49mc", 3, true)
	if ansi.Strip(out) != "abc" || strings.Contains(out, colorSequence(p[0], true)) || !strings.Contains(out, ThemeBackground(*p)+"b\x1b[49mc") || !strings.Contains(out, colorSequence(p[5], false)) {
		t.Fatal(out)
	}
}
