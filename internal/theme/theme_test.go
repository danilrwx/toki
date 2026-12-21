// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package theme

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltins(t *testing.T) {
	dir := t.TempDir()
	for name := range builtins {
		p, err := Load(dir, name)
		if err != nil || p == nil {
			t.Fatalf("%s: %v", name, err)
		}

		for _, color := range p {
			if !colorPattern.MatchString(color) {
				t.Fatalf("%s: %q", name, color)
			}
		}
	}

	p, err := Load(dir, "ansi")
	if err != nil || p != nil {
		t.Fatalf("ansi: %v %v", p, err)
	}
}

func TestCustomTheme(t *testing.T) {
	dir := t.TempDir()

	var b strings.Builder
	b.WriteString("scheme: Example\npalette:\n")

	for i := 0; i < 16; i++ {
		fmt.Fprintf(&b, "  base%02X: '%06x'\n", i, i)
	}

	path := filepath.Join(dir, "example.yaml")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	p, err := Load(dir, "example")
	if err != nil || p[15] != "#00000f" {
		t.Fatalf("%v: %v", p, err)
	}

	for _, bad := range []string{"../example", "missing", "UPPER", "x/y"} {
		if _, err := Load(dir, bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}

	if err := os.WriteFile(path, []byte(strings.Replace(b.String(), "base0F: '00000f'", "base0F: '\\x1b[0m'", 1)), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(dir, "example"); err == nil {
		t.Fatal("accepted invalid color")
	}

	if err := os.WriteFile(filepath.Join(dir, "dracula.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(dir, "dracula"); err == nil {
		t.Fatal("accepted name collision")
	}
}
