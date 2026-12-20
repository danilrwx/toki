// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"slices"
)

type Widget string

const (
	WidgetModel       Widget = "model"
	WidgetEffort      Widget = "effort"
	WidgetContext     Widget = "context"
	WidgetUsage       Widget = "usage"
	WidgetCost        Widget = "cost"
	WidgetLimits      Widget = "limits"
	WidgetGitBranch   Widget = "git_branch"
	WidgetGitWorktree Widget = "git_worktree"
)

type Statusline struct {
	Left  []Widget `yaml:"left"`
	Right []Widget `yaml:"right"`
}

func (s Statusline) Widgets() (left, right []Widget) {
	left, right = s.Left, s.Right
	if left == nil {
		left = []Widget{WidgetModel, WidgetEffort, WidgetContext, WidgetUsage, WidgetCost}
	}

	if right == nil {
		right = []Widget{WidgetLimits}
	}

	return left, right
}

func (s Statusline) Has(w Widget) bool {
	left, right := s.Widgets()
	return slices.Contains(left, w) || slices.Contains(right, w)
}

func (s Statusline) validate() error {
	left, right := s.Widgets()

	seen := make(map[Widget]bool)

	for _, side := range [][]Widget{left, right} {
		for _, w := range side {
			switch w {
			case WidgetModel, WidgetEffort, WidgetContext, WidgetUsage, WidgetCost, WidgetLimits, WidgetGitBranch, WidgetGitWorktree:
			default:
				return fmt.Errorf("ui.statusline: unknown widget %q", w)
			}

			if seen[w] {
				return fmt.Errorf("ui.statusline: duplicate widget %q", w)
			}

			seen[w] = true
		}
	}

	return nil
}
