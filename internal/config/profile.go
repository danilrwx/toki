// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/danilrwx/toki/internal/theme"
)

// ProfileNames lists the supported profiles in picker order.
var ProfileNames = []string{"toki", "pi", "codex", "claude"}

func profileName(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func (u UI) ProfileName() string    { return cmp.Or(profileName(u.Profile), "toki") }
func (u UI) AppearanceName() string { return cmp.Or(profileName(u.AppearancePreset), u.ProfileName()) }
func (u UI) KeymapName() string     { return cmp.Or(profileName(u.Keymap), u.ProfileName()) }

func preset(name string) UI {
	var u UI

	a := &u.Appearance

	switch name {
	case "pi":
		u.PromptBackground = true
		a.Input = theme.Block{Marker: "none", Rules: "both"}
		a.User.Marker = "none"
		a.HideStats, a.HidePhrases = true, true
	case "codex":
		u.InputBackground, u.PromptBackground = true, true
		a.Input = theme.Block{Marker: "›", X: new(1), Y: new(1)}
		a.User.Marker = "›"
		a.HideStats, a.HideSingleToolCount = true, true
	case "claude":
		u.CodeBackground, u.ShowBash = true, true
		a.Input = theme.Block{Marker: "❯", Rules: "both"}
		a.User.Marker, a.Reply.Marker = "❯", "●"
		a.ToolMarker, a.ToolIndent = "●", 2
		a.DetailedTools, a.HideSingleToolCount = true, true
	}

	return u
}

// Seed the strict decoder with defaults. Keep the explicit keys separately:
// even a value equal to today's default must survive switching presets.
func (cfg *File) initProfile(data []byte) error {
	var source struct {
		UI struct {
			Profile          string         `yaml:"profile"`
			AppearancePreset string         `yaml:"appearance_preset"`
			Keymap           string         `yaml:"keymap"`
			Fields           map[string]any `yaml:",inline"`
		} `yaml:"ui"`
	}

	if err := yaml.Unmarshal(data, &source); err != nil {
		return err
	}

	raw := source.UI

	u := UI{Profile: raw.Profile, AppearancePreset: raw.AppearancePreset, Keymap: raw.Keymap}
	for _, field := range []struct{ key, name string }{
		{"profile", u.ProfileName()},
		{"appearance_preset", u.AppearanceName()},
		{"keymap", u.KeymapName()},
	} {
		if !slices.Contains(ProfileNames, field.name) {
			return fmt.Errorf("ui.%s: unknown profile %q (expected %s)", field.key, field.name, strings.Join(ProfileNames, ", "))
		}
	}

	cfg.UI = preset(u.AppearanceName())
	cfg.UI.Statusline.preset = u.AppearanceName()
	cfg.profileFields = make(map[string]bool)

	for key, value := range raw.Fields {
		if visualKey(key) {
			rememberFields(cfg.profileFields, key, value)
		}
	}

	return nil
}

func visualKey(key string) bool {
	return key == "appearance" || key == "show_bash" || strings.HasSuffix(key, "_background")
}

func rememberFields(fields map[string]bool, key string, value any) {
	if nested, ok := value.(map[string]any); ok {
		for k, v := range nested {
			rememberFields(fields, key+"."+k, v)
		}
	} else if value != nil {
		fields[key] = true
	}
}

// WithProfile replaces inherited values only. Keep explicit configuration
// and edits made since loading, even if they match the next preset.
func (cfg File) WithProfile(profile, appearance, keymap string) File {
	u := &cfg.UI
	old := preset(u.AppearanceName())
	u.Profile, u.AppearancePreset, u.Keymap = profile, appearance, keymap
	next := preset(u.AppearanceName())

	cfg.profileFields = maps.Clone(cfg.profileFields)
	if cfg.profileFields == nil {
		cfg.profileFields = make(map[string]bool)
	}

	visualChanges(u, &old, func(key string, _, _ reflect.Value) { cfg.profileFields[key] = true })
	visualChanges(u, &next, func(key string, current, after reflect.Value) {
		if !cfg.profileFields[key] {
			current.Set(after)
		}
	})
	u.Statusline.preset = u.AppearanceName()

	return cfg
}

// Walk the same leaves for preview and persistence. Serializing Appearance
// wholesale would pin inherited settings and drop explicit false via omitempty.
func visualChanges(current, next *UI, visit func(string, reflect.Value, reflect.Value)) {
	var walk func(string, reflect.Value, reflect.Value)

	walk = func(path string, c, n reflect.Value) {
		if reflect.DeepEqual(c.Interface(), n.Interface()) {
			return
		}

		if c.Kind() != reflect.Struct {
			visit(path, c, n)
			return
		}

		for i := range c.NumField() {
			key, _, _ := strings.Cut(c.Type().Field(i).Tag.Get("yaml"), ",")
			if path == "" {
				if !visualKey(key) {
					continue
				}
			} else {
				key = path + "." + key
			}

			walk(key, c.Field(i), n.Field(i))
		}
	}
	walk("", reflect.ValueOf(current).Elem(), reflect.ValueOf(next).Elem())
}
