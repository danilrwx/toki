// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/theme"
)

func readProfile(t *testing.T, ui string) File {
	t.Helper()

	cfg, err := (File{}).decode("fixture", []byte("ui: "+ui))
	if err != nil {
		t.Fatal(err)
	}

	return cfg
}

func TestProfileNames(t *testing.T) {
	if !slices.Equal(ProfileNames, []string{"toki", "pi", "codex", "claude"}) {
		t.Fatal(ProfileNames)
	}

	for _, name := range ProfileNames {
		raw := strings.ToUpper(name)

		u := readProfile(t, "{profile: "+raw+"}").UI
		if u.Profile != raw || u.AppearancePreset != "" || u.Keymap != "" || u.ProfileName() != name || u.AppearanceName() != name || u.KeymapName() != name {
			t.Fatal(u)
		}
	}

	u := readProfile(t, `{profile: Pi, appearance_preset: Codex, keymap: Claude}`).UI
	if u.ProfileName() != "pi" || u.AppearanceName() != "codex" || u.KeymapName() != "claude" || !u.InputBackground || !u.Statusline.Has(WidgetEffort) {
		t.Fatal(u)
	}

	for _, key := range []string{"profile", "appearance_preset", "keymap"} {
		_, err := (File{}).decode("fixture", []byte("ui: {"+key+": unknown}"))
		if err == nil || !strings.Contains(err.Error(), "ui."+key) {
			t.Fatal(key, err)
		}
	}
}

func TestProfilePreview(t *testing.T) {
	cfg := readProfile(t, "{}")

	u := cfg.UI
	if u.ProfileName() != "toki" || u.KeymapName() != "toki" || u.AppearanceName() != "toki" || u.Appearance != (theme.Appearance{}) {
		t.Fatal(u)
	}

	pi := cfg.WithProfile("Pi", "", "")
	if !pi.UI.PromptBackground || pi.UI.Appearance.Input.Rules != "both" || !pi.UI.Appearance.HideStats || !pi.UI.Statusline.Has(WidgetUsage) {
		t.Fatal(pi.UI)
	}

	codex := pi.WithProfile("Codex", "", "")

	input := codex.UI.Appearance.Input
	if !codex.UI.InputBackground || input.Y == nil || *input.Y != 1 || input.Rules != "" || codex.UI.Statusline.Has(WidgetUsage) {
		t.Fatal(codex.UI)
	}

	claude := codex.WithProfile("Claude", "", "")

	a := claude.UI.Appearance
	if a.Input.Y != nil || claude.UI.InputBackground || !claude.UI.ShowBash || !a.DetailedTools || a.Input.Rules != "both" || a.HideStats {
		t.Fatal(claude.UI)
	}

	if got := claude.WithProfile("", "", ""); !reflect.DeepEqual(got.UI, u) {
		t.Fatal(got.UI)
	}

	for _, preview := range []File{pi, codex, claude} {
		loaded := readProfile(t, "{profile: "+preview.UI.Profile+"}")
		if !reflect.DeepEqual(preview.UI, loaded.UI) {
			t.Fatal(preview.UI, loaded.UI)
		}
	}
}

func TestProfileExplicitOverrides(t *testing.T) {
	cfg := readProfile(t, `{profile: Pi, prompt_background: false, input_background: false, show_bash: false,
 appearance: {input: {rules: both, marker: '', padding_y: 0}, hide_stats: false, detailed_tools: false, tool_indent: 0},
 statusline: {left: [context]}}`)
	for _, name := range []string{"pi", "codex", "claude", "toki", "pi"} {
		cfg = cfg.WithProfile(name, "", "")
		u := cfg.UI

		a := u.Appearance
		if u.PromptBackground || u.InputBackground || u.ShowBash || a.Input.Rules != "both" || a.Input.Marker != "" || a.Input.Y == nil || *a.Input.Y != 0 || a.HideStats || a.DetailedTools || a.ToolIndent != 0 {
			t.Fatal(name, u)
		}

		left, right := u.Statusline.Widgets()
		if !slices.Equal(left, []Widget{WidgetContext}) || slices.Contains(right, WidgetContext) {
			t.Fatal(name, left, right)
		}
	}
}

func TestSaveProfileWithoutPinningDefaults(t *testing.T) {
	dir := t.TempDir()
	path := writeCfg(t, dir, "config.yaml", "ui: {profile: pi, appearance: {hide_phrases: false}}\n")
	load := func() File {
		t.Helper()

		cfg, err := (Paths{Config: dir}).Inspect(path)
		if err != nil {
			t.Fatal(err)
		}

		return cfg
	}
	old := load()
	next := old.WithProfile("Claude", "Codex", "Pi")
	next.UI.Appearance.HideStats = false

	next.UI.Appearance.Input.Marker = ">"
	if err := next.SaveAppearance(old); err != nil {
		t.Fatal(err)
	}

	got := load()
	if !reflect.DeepEqual(got.UI, next.UI) {
		t.Fatal(got.UI, next.UI)
	}

	back := got.WithProfile("pi", "", "")
	if err := back.SaveAppearance(got); err != nil {
		t.Fatal(err)
	}

	u := load().UI
	if u.InputBackground || u.Appearance.Input.Y != nil || u.Appearance.Input.Marker != ">" || u.Appearance.HidePhrases || u.Appearance.HideStats || u.KeymapName() != "pi" || !u.Statusline.Has(WidgetUsage) {
		t.Fatal(u)
	}
}

func TestProfileKeepsLiveEditsAcrossMatchingPreset(t *testing.T) {
	cfg := readProfile(t, `{profile: claude, statusline: {right: []}}`)
	cfg.UI.Appearance.Input.Marker = "›"
	cfg.UI.CodeBackground = false

	preview := cfg.WithProfile("codex", "", "").WithProfile("claude", "", "")
	if preview.UI.Appearance.Input.Marker != "›" || preview.UI.CodeBackground {
		t.Fatal(preview.UI)
	}

	if _, right := preview.UI.Statusline.Widgets(); len(right) != 0 {
		t.Fatal(right)
	}
	// The preview must not mark fields explicit on the original config.
	cfg.UI.Appearance.Input.Marker = "❯"

	cfg.UI.CodeBackground = true
	if got := cfg.WithProfile("pi", "", ""); got.UI.CodeBackground || got.UI.Appearance.Input.Marker != "none" {
		t.Fatal(got.UI)
	}
}
