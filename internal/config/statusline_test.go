// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"slices"
	"strings"
	"testing"
)

func TestStatuslineDefaults(t *testing.T) {
	left, right := (Statusline{}).Widgets()
	if !slices.Equal(left, []Widget{WidgetModel, WidgetEffort, WidgetGit}) || !slices.Equal(right, []Widget{WidgetContext, WidgetCost, WidgetLimits}) {
		t.Fatal(left, right)
	}

	for _, tc := range []struct {
		value       string
		left, right []Widget
	}{
		{"left: [context, cost]", []Widget{WidgetContext, WidgetCost}, []Widget{WidgetLimits}},
		{"left: [session], right: [session_id]", []Widget{WidgetSession}, []Widget{WidgetSessionID}},
		{"right: [git]", []Widget{WidgetModel, WidgetEffort}, []Widget{WidgetGit}},
	} {
		cfg, err := (File{}).decode("fixture.yaml", []byte("ui: {statusline: {"+tc.value+"}}"))
		if err != nil {
			t.Fatal(err)
		}

		left, right = cfg.UI.Statusline.Widgets()
		if !slices.Equal(left, tc.left) || !slices.Equal(right, tc.right) {
			t.Fatal(tc.value, left, right)
		}
	}
}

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
	if len(left) != 0 || !slices.Equal(right, []Widget{WidgetContext, WidgetCost, WidgetLimits}) {
		t.Fatal(left, right)
	}

	for _, tc := range []struct{ value, want string }{
		{"{left: [typo]}", `unknown widget "typo"`},
		{"{left: [limits], right: [limits]}", `duplicate widget "limits"`},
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
