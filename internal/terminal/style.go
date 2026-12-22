// Copyright 2026 Daniil Antoshin
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package terminal renders text and handles terminal-specific output.
package terminal

import (
	"unicode"

	"github.com/charmbracelet/lipgloss"
)

// Keep prose on the terminal default foreground and all surfaces on its
// background. Accents and syntax use terminal palette slots, not fixed RGB.
var (
	Accent  = lipgloss.NewStyle().Bold(true)
	Warning = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.ANSIColor(1))
	Marker  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.ANSIColor(6))
	Link    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.ANSIColor(4))
	Dim     = lipgloss.NewStyle().Faint(true)
)

func Clean(r rune) rune {
	if unicode.IsControl(r) && r != '\n' && r != '\t' {
		return -1
	}

	return r
}
