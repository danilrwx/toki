// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package theme

import (
	"bytes"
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

func TestLoadErrorsAndCustomNames(t *testing.T) {
	dir := t.TempDir()

	valid := "base00: '#000000'\n"
	for i := 1; i < 16; i++ {
		valid += fmt.Sprintf("base%02X: '112233'\n", i)
	}

	write := func(name, data string) {
		t.Helper()

		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	p, err := Load(dir, "custom-1")
	if err == nil || p != nil {
		t.Fatal("missing custom theme loaded")
	}

	write("custom-1.yaml", valid)

	p, err = Load(dir, "custom-1")
	if err != nil || p == nil || p[0] != "#000000" || p[15] != "#112233" {
		t.Fatal(p, err)
	}

	write("custom-2.yaml", "palette:\n"+valid)

	if p, err := Load(dir, "custom-2"); err != nil || p == nil || p[3] != "#112233" {
		t.Fatal("nested palette failed", err)
	}

	write("named", "")

	if p, err := Load(dir, "missing"); err == nil || p != nil {
		t.Fatal("missing theme loaded")
	}

	conflict := t.TempDir()
	if err := os.WriteFile(filepath.Join(conflict, "ansi.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(conflict, "ansi"); err == nil {
		t.Fatal("conflicting ansi accepted")
	}

	for _, name := range []string{"../escape", "Upper", "-bad", "", "a/b"} {
		if name == "" {
			continue
		}

		if _, err := Load(dir, name); err == nil {
			t.Fatalf("accepted unsafe name %q", name)
		}
	}

	if p, err := Load(dir, ""); err != nil || p != nil {
		t.Fatal("ansi must stay unchanged", p, err)
	}
}

func TestLoadFileValidation(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "folder.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(dir, "folder"); err == nil || !strings.Contains(err.Error(), "regular") {
		t.Fatal("directory accepted", err)
	}

	write := func(data string) error {
		t.Helper()

		if err := os.WriteFile(filepath.Join(dir, "check.yaml"), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}

		_, err := Load(dir, "check")

		return err
	}
	for _, bad := range []string{
		"base00: nope\n",
		"---\na: b\n---\nc: d\n",
		"base00: '#123456'\n",
		string(bytes.Repeat([]byte("a"), 65537)),
	} {
		if err := write(bad); err == nil {
			t.Fatalf("accepted invalid theme %q", bad[:min(len(bad), 20)])
		}
	}

	if err := write("base00: '#123456'\nbase01: bad\n"); err == nil {
		t.Fatal("bad color accepted")
	}
}

func TestAvailableAndAppearanceValidation(t *testing.T) {
	dir := t.TempDir()

	valid := "base00: '#000000'\n"
	for i := 1; i < 16; i++ {
		valid += fmt.Sprintf("base%02X: '112233'\n", i)
	}

	for name, data := range map[string]string{"custom.yaml": valid, "bad.yaml": "nope", "UPPER.yaml": valid, "ignore.txt": valid} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	avail := Available(dir)
	if _, ok := avail["ansi"]; !ok {
		t.Fatal("ansi missing")
	}

	if _, ok := avail["custom"]; !ok {
		t.Fatal("custom theme missing")
	}

	if _, ok := avail["UPPER"]; ok {
		t.Fatal("invalid custom name listed")
	}

	if _, ok := avail["bad"]; ok {
		t.Fatal("invalid custom theme listed")
	}

	for name := range builtins {
		if _, ok := avail[name]; !ok {
			t.Fatalf("builtin %s missing", name)
		}
	}

	if !ValidColor("") || !ValidColor("base0A") || !ValidColor("#A0b1C2") || ValidColor("base10") || ValidColor("#123") {
		t.Fatal("color validation")
	}

	if err := (Appearance{}).Validate(); err != nil {
		t.Fatal(err)
	}

	if err := (Appearance{ToolIndent: 3}).Validate(); err == nil {
		t.Fatal("bad indent accepted")
	}

	if err := (Appearance{ToolWidth: 70}).Validate(); err == nil {
		t.Fatal("bad width accepted")
	}

	if err := (Appearance{ToolMarker: "x"}).Validate(); err == nil {
		t.Fatal("bad marker accepted")
	}

	if err := (Appearance{MaxLines: 13}).Validate(); err == nil {
		t.Fatal("bad lines accepted")
	}

	if err := (Appearance{MaxLines: -1}).Validate(); err == nil {
		t.Fatal("negative lines accepted")
	}

	goodX, goodY := 8, 3
	badX, badY := 9, 0

	if err := (Appearance{Input: Block{X: &goodX, Y: &goodY}}).Validate(); err != nil {
		t.Fatal(err)
	}

	if err := (Appearance{Input: Block{X: &badX}}).Validate(); err == nil {
		t.Fatal("bad x accepted")
	}

	if err := (Appearance{Reply: Block{Y: &badY}}).Validate(); err != nil {
		t.Fatal(err)
	}

	badY = -1
	if err := (Appearance{Code: Block{Y: &badY}}).Validate(); err == nil {
		t.Fatal("bad y accepted")
	}

	if err := (Appearance{User: Block{Fill: "red"}}).Validate(); err == nil {
		t.Fatal("bad color accepted")
	}
}
