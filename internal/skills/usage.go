// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type Usage struct {
	Loads int               `json:"loads"`
	Chats map[string]string `json:"chats,omitempty"`
	Last  string            `json:"last,omitempty"`
}

type UsageStore struct {
	Path string
	Chat string
}

func (s UsageStore) Record(names []string, paths map[string]string) error {
	if s.Path == "" || s.Chat == "" || len(names) == 0 {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}

	f, err := os.OpenFile(s.Path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}

	all := readUsage(f)
	now := time.Now().UTC().Format(time.RFC3339)

	seen := make(map[string]bool)
	for _, name := range names {
		if paths[name] == "" || seen[paths[name]] {
			continue
		}

		seen[paths[name]] = true

		u := all[name]
		if u.Chats == nil {
			u.Chats = map[string]string{}
		}

		u.Loads++
		u.Chats[s.Chat] = now
		u.Last = now
		all[name] = u
	}

	if _, err := f.Seek(0, 0); err != nil {
		return err
	}

	if err := f.Truncate(0); err != nil {
		return err
	}

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")

	if err := enc.Encode(all); err != nil {
		return err
	}

	return f.Sync()
}

func readUsage(f *os.File) map[string]Usage {
	if _, err := f.Seek(0, 0); err != nil {
		return map[string]Usage{}
	}

	var out map[string]Usage
	if json.NewDecoder(f).Decode(&out) != nil || out == nil {
		return map[string]Usage{}
	}

	return out
}

func (s UsageStore) Read() map[string]Usage {
	f, err := os.Open(s.Path)
	if err != nil {
		return map[string]Usage{}
	}
	defer func() { _ = f.Close() }()

	if syscall.Flock(int(f.Fd()), syscall.LOCK_SH) != nil {
		return map[string]Usage{}
	}

	return readUsage(f)
}
