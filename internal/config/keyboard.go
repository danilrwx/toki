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

// A per-key binding wins over a legacy toggle (including explicit false),
// which in turn wins over the active profile.
func (cfg *File) KeyAction(key string) string {
	if action, ok := cfg.UI.Keybindings[key]; ok {
		return action
	}

	profile := cfg.UI.KeymapName()

	switch key {
	case "enter":
		if profile == "claude" {
			return SendOrQueue
		}

		return SendOrSteer
	case "ctrl_enter":
		if enabled := cfg.UI.QueueCtrlEnter; enabled != nil {
			if *enabled {
				return SendOrQueue
			}

			return Newline
		}

		if profile == "claude" {
			return SendOrSteer
		}

		return SendOrQueue
	case "alt_enter":
		if enabled := cfg.UI.QueueAltEnter; enabled != nil {
			if *enabled {
				return Queue
			}

			return Newline
		}

		if profile == "pi" {
			return SendOrQueue
		}
	case "ctrl_q":
		enabled := cfg.UI.QueueCtrlQ
		if enabled == nil && profile == "toki" || enabled != nil && *enabled {
			return Queue
		}

		return Disabled
	case "ctrl_j", "shift_enter":
	default:
		return ""
	}

	return Newline
}

// Reset shortcuts without pinning the current profile's defaults as overrides.
func (cfg *File) ResetKeybindings() error {
	changes := []setting{{"keybindings", Keybindings{}}}
	if cfg.UI.QueueCtrlEnter != nil {
		changes = append(changes, setting{"queue_ctrl_enter", nil})
	}

	if cfg.UI.QueueAltEnter != nil {
		changes = append(changes, setting{"queue_alt_enter", nil})
	}

	if cfg.UI.QueueCtrlQ != nil {
		changes = append(changes, setting{"queue_ctrl_q", nil})
	}

	if err := cfg.saveSettings("ui", changes...); err != nil {
		return err
	}

	cfg.UI.Keybindings = nil
	cfg.UI.QueueCtrlEnter, cfg.UI.QueueAltEnter, cfg.UI.QueueCtrlQ = nil, nil, nil

	return nil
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
