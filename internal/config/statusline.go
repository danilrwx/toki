// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"slices"
)

type Widget string

const (
	WidgetCWD       Widget = "cwd"
	WidgetCache     Widget = "cache"
	WidgetFresh     Widget = "fresh"
	WidgetDuration  Widget = "duration"
	WidgetGitDiff   Widget = "git_diff"
	WidgetGitDirty  Widget = "git_dirty"
	WidgetQueue     Widget = "queue"
	WidgetTurnCost  Widget = "turn_cost"
	WidgetGitSync   Widget = "git_sync"
	WidgetSpeed     Widget = "speed"
	WidgetSession   Widget = "session"
	WidgetSessionID Widget = "session_id"

	WidgetModel   Widget = "model"
	WidgetEffort  Widget = "effort"
	WidgetContext Widget = "context"
	WidgetUsage   Widget = "usage"
	WidgetCost    Widget = "cost"
	WidgetLimits  Widget = "limits"
	WidgetGit     Widget = "git"

	legacyGitBranch   Widget = "git_branch"
	legacyGitWorktree Widget = "git_worktree"
)

type Statusline struct {
	Left  []Widget `yaml:"left" json:"left"`
	Right []Widget `yaml:"right" json:"right"`
}

func StatuslineWidgets() []Widget {
	return []Widget{WidgetModel, WidgetEffort, WidgetContext, WidgetUsage, WidgetCost, WidgetLimits, WidgetGit, WidgetCWD, WidgetCache, WidgetFresh, WidgetDuration, WidgetGitDiff, WidgetGitDirty, WidgetQueue, WidgetTurnCost, WidgetGitSync, WidgetSpeed, WidgetSession, WidgetSessionID}
}

func (s Statusline) Widgets() (left, right []Widget) {
	left, right = s.Left, s.Right
	if left == nil {
		left = []Widget{WidgetModel, WidgetEffort, WidgetGit}
		left = slices.DeleteFunc(left, func(w Widget) bool { return slices.Contains(s.Right, w) })
	}

	if right == nil {
		right = []Widget{WidgetContext, WidgetCost, WidgetLimits}
		right = slices.DeleteFunc(right, func(w Widget) bool { return slices.Contains(s.Left, w) })
	}

	return left, right
}

func (s Statusline) Has(w Widget) bool {
	left, right := s.Widgets()
	return slices.Contains(left, w) || slices.Contains(right, w)
}

func (s *Statusline) normalize() error {
	left, right := s.Widgets()

	available := StatuslineWidgets()
	seen := make(map[Widget]bool)

	for _, side := range [][]Widget{left, right} {
		for _, w := range side {
			if w != legacyGitBranch && w != legacyGitWorktree && !slices.Contains(available, w) {
				return fmt.Errorf("ui.statusline: unknown widget %q", w)
			}

			if seen[w] {
				return fmt.Errorf("ui.statusline: duplicate widget %q", w)
			}

			seen[w] = true
		}
	}

	// Keep the first Git entry in display order, even when old names span both sides.
	gitSeen := false

	for _, side := range []*[]Widget{&s.Left, &s.Right} {
		out := (*side)[:0]
		for _, w := range *side {
			switch w {
			case WidgetGit, legacyGitBranch, legacyGitWorktree:
				if gitSeen {
					continue
				}

				gitSeen, w = true, WidgetGit
			}

			out = append(out, w)
		}

		*side = out
	}

	return nil
}
