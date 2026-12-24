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

package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestExtendedQueueKeysAreDistinct(t *testing.T) {
	for _, tc := range []struct {
		sequence string
		want     tea.KeyType
		name     string
	}{
		{"?CSI[49 51 59 53 117]?", tea.KeyF20, "Ctrl+Enter"},
		{"?CSI[49 51 59 51 117]?", tea.KeyF19, "Alt+Enter"},
	} {
		msg, ok := extendedKey(sequence(tc.sequence))
		if !ok || msg.Type != tc.want {
			t.Errorf("%s sequence = %#v, %v", tc.name, msg, ok)
		}
	}
}

type sequence string

func (s sequence) String() string { return string(s) }
