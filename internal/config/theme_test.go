// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestThemePaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	for _, tc := range []struct{ xdg, want string }{
		{"", filepath.Join(home, ".config", "toki", "themes")},
		{"relative", filepath.Join(home, ".config", "toki", "themes")},
		{filepath.Join(home, "xdg"), filepath.Join(home, "xdg", "toki", "themes")},
	} {
		t.Setenv("XDG_CONFIG_HOME", tc.xdg)

		paths, err := LocalPaths()
		if err != nil || paths.Themes != tc.want {
			t.Fatalf("XDG_CONFIG_HOME=%q: %q, %v", tc.xdg, paths.Themes, err)
		}
	}
}

func TestThemeConfig(t *testing.T) {
	dir := t.TempDir()

	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("ui: {theme: github-light, code_background: true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := (Paths{Config: dir}).Inspect(cfg)
	if err != nil || got.Palette == nil || !got.UI.CodeBackground || got.Palette[0] != "#ffffff" {
		t.Fatalf("%+v: %v", got.UI, err)
	}

	if err := os.WriteFile(cfg, []byte("ui: {theme: missing}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := (Paths{Config: dir}).Inspect(cfg); err == nil {
		t.Fatal("accepted missing theme")
	}
}
