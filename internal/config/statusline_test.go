// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"slices"
	"strings"
	"testing"
)

func TestStatuslineConfig(t *testing.T) {
	cfg, err := (File{}).decode("fixture.yaml", []byte("ui: {statusline: {left: [git_worktree, model], right: [limits, git_branch]}}"))
	if err != nil {
		t.Fatal(err)
	}

	left, right := cfg.UI.Statusline.Widgets()
	if !slices.Equal(left, []Widget{WidgetGit, WidgetModel}) || !slices.Equal(right, []Widget{WidgetLimits}) {
		t.Fatal(left, right)
	}

	cfg, err = (File{}).decode("fixture.yaml", []byte("ui: {statusline: {left: []}}"))
	if err != nil {
		t.Fatal(err)
	}

	left, right = cfg.UI.Statusline.Widgets()
	if len(left) != 0 || !slices.Equal(right, []Widget{WidgetLimits}) {
		t.Fatal(left, right)
	}

	for _, tc := range []struct{ value, want string }{
		{"{left: [typo]}", `unknown widget "typo"`},
		{"{left: [limits]}", `duplicate widget "limits"`},
		{"{left: [git], right: [git]}", `duplicate widget "git"`},
		{"{left: [model, model]}", `duplicate widget "model"`},
		{"{left: [model], rigth: []}", "field rigth not found"},
	} {
		_, err := (File{}).decode("fixture.yaml", []byte("ui: {statusline: "+tc.value+"}"))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(tc.value, err)
		}
	}
}
