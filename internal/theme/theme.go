// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

// Package theme loads Base16 palettes without consulting the terminal.
package theme

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Palette contains the Base16 colors, in base00 through base0F order.
type Palette [16]string

var builtins = map[string]string{
	"github-dark":      "0d1117 161b22 30363d 484f58 8b949e c9d1d9 b1bac4 f0f6fc ff7b72 ffa657 d29922 3fb950 39c5cf 58a6ff bc8cff f78166",
	"github-light":     "ffffff f6f8fa d0d7de afb8c1 57606a 24292f 32383f 1f2328 cf222e bc4c00 9a6700 1a7f37 1b7c83 0969da 8250df a40e26",
	"gruvbox-dark":     "282828 3c3836 504945 665c54 bdae93 d5c4a1 ebdbb2 fbf1c7 fb4934 fe8019 fabd2f b8bb26 8ec07c 83a598 d3869b d65d0e",
	"gruvbox-light":    "fbf1c7 ebdbb2 d5c4a1 bdae93 665c54 504945 3c3836 282828 9d0006 af3a03 b57614 79740e 427b58 076678 8f3f71 d65d0e",
	"solarized-dark":   "002b36 073642 586e75 657b83 839496 93a1a1 eee8d5 fdf6e3 dc322f cb4b16 b58900 859900 2aa198 268bd2 6c71c4 d33682",
	"solarized-light":  "fdf6e3 eee8d5 93a1a1 839496 657b83 586e75 073642 002b36 dc322f cb4b16 b58900 859900 2aa198 268bd2 6c71c4 d33682",
	"dracula":          "282a36 343746 44475a 6272a4 9ea8c7 f8f8f2 f1f2f8 ffffff ff5555 ffb86c f1fa8c 50fa7b 8be9fd 80bfff bd93f9 ff79c6",
	"nord":             "2e3440 3b4252 434c5e 4c566a d8dee9 e5e9f0 eceff4 8fbcbb bf616a d08770 ebcb8b a3be8c 88c0d0 81a1c1 b48ead 5e81ac",
	"catppuccin-mocha": "1e1e2e 181825 313244 45475a 585b70 cdd6f4 f5e0dc b4befe f38ba8 fab387 f9e2af a6e3a1 94e2d5 89b4fa cba6f7 f2cdcd",
	"catppuccin-latte": "eff1f5 e6e9ef ccd0da bcc0cc 9ca0b0 4c4f69 dc8a78 7287fd d20f39 fe640b df8e1d 40a02b 179299 1e66f5 8839ef dd7878",
}

var (
	namePattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	colorPattern = regexp.MustCompile(`^#?[0-9a-fA-F]{6}$`)
)

// Load resolves a built-in or a file in dir. An empty name selects ansi.
// A nil palette denotes the unchanged terminal palette.
func Load(dir, name string) (*Palette, error) {
	if name == "" {
		name = "ansi"
	}

	if !namePattern.MatchString(name) {
		return nil, fmt.Errorf("invalid theme name %q", name)
	}

	path := filepath.Join(dir, name+".yaml")

	values, builtin := builtins[name]
	if builtin || name == "ansi" {
		if _, err := os.Lstat(path); err == nil {
			return nil, fmt.Errorf("custom theme %q conflicts with a built-in theme", name)
		} else if !os.IsNotExist(err) {
			return nil, err
		}

		if name == "ansi" {
			return nil, nil
		}

		fields := strings.Fields(values)
		if len(fields) != 16 {
			return nil, fmt.Errorf("invalid built-in theme %q", name)
		}

		var p Palette

		for i, value := range fields {
			if !colorPattern.MatchString(value) {
				return nil, fmt.Errorf("invalid built-in theme %q", name)
			}

			p[i] = "#" + value
		}

		return &p, nil
	}

	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("theme %q: %w", name, err)
	}

	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("theme %q: file must be regular", name)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("theme %q: %w", name, err)
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil {
		return nil, err
	}

	if len(data) > 65536 {
		return nil, fmt.Errorf("theme %q exceeds 64 KiB", name)
	}

	var raw map[string]any

	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("theme %q: %w", name, err)
	}

	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("theme %q: expected one YAML document", name)
	}

	if nested, ok := raw["palette"].(map[string]any); ok {
		raw = nested
	}

	var p Palette
	for i := range p {
		key := fmt.Sprintf("base%02X", i)

		value, ok := raw[key].(string)
		if !ok {
			value, ok = raw[strings.ToLower(key)].(string)
		}

		if !ok || !colorPattern.MatchString(value) {
			return nil, fmt.Errorf("theme %q: %s must be a quoted six-digit hex color", name, key)
		}

		p[i] = "#" + strings.TrimPrefix(value, "#")
	}

	return &p, nil
}

// Available returns a snapshot of loadable palettes for the theme picker.
func Available(dir string) map[string]*Palette {
	palettes := make(map[string]*Palette)
	add := func(name string) {
		if p, err := Load(dir, name); err == nil {
			palettes[name] = p
		}
	}
	add("ansi")

	for name := range builtins {
		add(name)
	}

	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if name, ok := strings.CutSuffix(entry.Name(), ".yaml"); ok && namePattern.MatchString(name) {
			add(name)
		}
	}

	return palettes
}
