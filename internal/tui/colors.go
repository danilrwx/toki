// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import "github.com/charmbracelet/lipgloss"

// RenderTheme maps these ANSI slots to the active Base16 palette.
const (
	red    lipgloss.ANSIColor = 1
	green  lipgloss.ANSIColor = 2
	gold   lipgloss.ANSIColor = 3
	blue   lipgloss.ANSIColor = 4
	violet lipgloss.ANSIColor = 5
	cyan   lipgloss.ANSIColor = 6
)

func ink(color lipgloss.ANSIColor, text string) string {
	if text == "" {
		return ""
	}

	return lipgloss.NewStyle().Foreground(color).Render(text)
}

func pressureColor(used float64) lipgloss.ANSIColor {
	switch {
	case used >= 95:
		return red
	case used >= 80:
		return gold
	case used >= 50:
		return blue
	default:
		return green
	}
}

func usageValue(key, value string) string {
	switch key {
	case "Input", "  Uncached":
		return ink(blue, value)
	case "  Cache read", "Without reads":
		return ink(green, value)
	case "Output":
		return ink(violet, value)
	case "Est. cost":
		return ink(gold, value)
	default:
		return value
	}
}
