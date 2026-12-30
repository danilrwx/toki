// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKeyboardProfiles(t *testing.T) {
	for _, tc := range []struct{ name, enter, ctrl, alt, q string }{
		{"toki", SendOrSteer, SendOrQueue, Newline, Queue},
		{"pi", SendOrSteer, SendOrQueue, SendOrQueue, Disabled},
		{"claude", SendOrQueue, SendOrSteer, Newline, Disabled},
		{"codex", SendOrSteer, SendOrQueue, Newline, Disabled},
	} {
		cfg := File{}
		cfg.UI.Profile = "claude"

		cfg.UI.Keymap = tc.name
		for key, want := range map[string]string{"enter": tc.enter, "ctrl_enter": tc.ctrl, "alt_enter": tc.alt, "ctrl_q": tc.q, "ctrl_j": Newline, "shift_enter": Newline} {
			if got := cfg.KeyAction(key); got != want {
				t.Errorf("%s %s: got %s, want %s", tc.name, key, got, want)
			}
		}
	}
}

func TestKeyboardProfileOverridesAndReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(`ui:
  profile: pi
  queue_ctrl_enter: false
  queue_alt_enter: false
  queue_ctrl_q: true
  keybindings: {ctrl_enter: send_or_steer}
`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := (Paths{}).Inspect(path)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.KeyAction("ctrl_enter") != SendOrSteer || cfg.KeyAction("alt_enter") != Newline || cfg.KeyAction("ctrl_q") != Queue {
		t.Fatal("wrong override precedence")
	}

	if err := cfg.ResetKeybindings(); err != nil {
		t.Fatal(err)
	}

	saved, err := (Paths{}).Inspect(path)
	if err != nil {
		t.Fatal(err)
	}

	for _, got := range []File{cfg, saved} {
		if got.KeyAction("alt_enter") != SendOrQueue || got.KeyAction("ctrl_q") != Disabled {
			t.Fatal("did not reset to pi")
		}

		got.UI.Keymap = "claude"
		if got.KeyAction("ctrl_enter") != SendOrSteer || got.KeyAction("alt_enter") != Newline {
			t.Fatal("reset pinned overrides")
		}
	}
}
