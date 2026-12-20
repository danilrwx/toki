// Copyright 2026 Toki contributors
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/danilrwx/toki/internal/config"
)

func TestThemeColors(t *testing.T) {
	const frame = "\x1b[1;36m❯\x1b[0m 界\n\x1b[31m-\x1b[0m\x1b[32m+\x1b[0m"
	for _, name := range append(config.Themes(), "") {
		got := ApplyTheme(frame, name, 6)
		if name == "" || name == "terminal" {
			if got != frame {
				t.Errorf("%q changed the default frame", name)
			}

			continue
		}

		if ansi.Strip(got) != "❯ 界  \n-+    " || strings.Count(got, "48;2;") != 5 || strings.Count(got, "38;2;") != 8 {
			t.Errorf("%s: %q", name, got)
		}
	}

	got := ApplyTheme(frame, "gruvbox-dark-hard", 6)
	for _, seq := range []string{"48;2;29;32;33", "38;2;235;219;178", "1;38;2;142;192;124", "38;2;251;73;52", "38;2;184;187;38"} {
		if !strings.Contains(got, seq) {
			t.Errorf("missing %s in %q", seq, got)
		}
	}
}
