// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"slices"
)

type Keybindings map[string]string

const (
	SendOrSteer = "send_or_steer"
	SendOrQueue = "send_or_queue"
	Newline     = "newline"
	Queue       = "queue"
	Disabled    = "disabled"
)

var (
	ComposerKeys    = []string{"enter", "ctrl_enter", "alt_enter", "shift_enter", "ctrl_j", "ctrl_q"}
	ComposerActions = []string{SendOrSteer, SendOrQueue, Newline, Queue, Disabled}
)

// Explicit bindings override the old queue toggles one key at a time.
func (cfg *File) KeyAction(key string) string {
	if action, ok := cfg.UI.Keybindings[key]; ok {
		return action
	}

	switch key {
	case "enter":
		return SendOrSteer
	case "ctrl_enter":
		if cfg.UI.QueueCtrlEnter == nil || *cfg.UI.QueueCtrlEnter {
			return SendOrQueue
		}
	case "alt_enter":
		if cfg.UI.QueueAltEnter != nil && *cfg.UI.QueueAltEnter {
			return Queue
		}
	case "ctrl_q":
		if cfg.UI.QueueCtrlQ != nil && !*cfg.UI.QueueCtrlQ {
			return Disabled
		}

		return Queue
	case "ctrl_j", "shift_enter":
	default:
		return ""
	}

	return Newline
}

func (cfg File) ValidateKeybindings() error {
	for key, action := range cfg.UI.Keybindings {
		if !slices.Contains(ComposerKeys, key) {
			return fmt.Errorf("ui.keybindings: unknown key %q", key)
		}

		if !slices.Contains(ComposerActions, action) {
			return fmt.Errorf("ui.keybindings.%s: expected send_or_steer, send_or_queue, newline, queue or disabled", key)
		}
	}

	for _, key := range ComposerKeys {
		if action := cfg.KeyAction(key); action == SendOrSteer || action == SendOrQueue {
			return nil
		}
	}

	return fmt.Errorf("ui.keybindings: keep at least one shortcut for sending messages")
}
