// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/danilrwx/toki/internal/filelock"
)

// The clock is for display, not ordering across windows. Reserving an order
// does not select a chat. Gaps after cancellations or crashes are intentional.
type activity struct {
	order uint64
	at    time.Time
}

var errInvalidOrder = errors.New("invalid activity marker")

func readOrder(path string) (uint64, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}

	if err != nil {
		return 0, err
	}

	if !info.Mode().IsRegular() {
		return 0, errors.New("activity marker is not a regular file")
	}

	if info.Size() > 20 {
		return 0, errInvalidOrder
	}

	// Empty markers predate ordered selection.
	if info.Size() == 0 {
		return 0, nil
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}

	order, err := strconv.ParseUint(string(raw), 10, 64)
	if err != nil {
		return 0, errInvalidOrder
	}

	return order, nil
}

// Caller holds the project directory lock.
func nextOrder(root string) (uint64, error) {
	n, err := readOrder(filepath.Join(root, "activity-seq"))
	if err != nil && !errors.Is(err, errInvalidOrder) {
		return 0, err
	}

	if n == 0 || selectionPointer(root) == "" {
		id, err := recoverSelection(root)
		if err != nil && !errors.Is(err, ErrNoSession) {
			return 0, err
		}

		if id != "" {
			published, err := readOrder(filepath.Join(root, id, "selected"))
			n = max(n, published)

			if err != nil {
				return 0, err
			}
		}
	}

	if n == ^uint64(0) {
		return 0, errors.New("session activity counter exhausted")
	}

	n++

	return n, writePrivate(root, "activity-seq", []byte(strconv.FormatUint(n, 10)))
}

func (s *Session) beginActivity(ctx context.Context, at time.Time) error {
	if s.dir == "" {
		return nil
	}

	if s.lock == nil {
		return errors.New("session not locked")
	}

	return filelock.WithDir(ctx, s.root, func() error {
		order, err := nextOrder(s.root)
		if err == nil {
			s.pendingActivity = activity{order, at}
		}

		return err
	})
}

func (s *Session) finishActivity()               { s.pendingActivity = activity{} }
func (s *Session) activateAt(at time.Time) error { return s.publish(activity{at: at}) }

func (s *Session) publish(a activity) error {
	if s.dir == "" {
		return nil
	}

	if s.lock == nil {
		return errors.New("session not locked")
	}

	if s.store != nil {
		return s.store.activate(s, a)
	}

	return fileStore{}.activate(s, a)
}

func (fileStore) activate(s *Session, a activity) error {
	// A committed turn may outlive its request context. Lock waits stay bounded.
	return filelock.WithDir(context.Background(), s.root, func() error {
		if a.order == 0 {
			var err error

			a.order, err = nextOrder(s.root)
			if err != nil {
				return err
			}
		}

		// Only an older reservation can be overtaken by another writer.
		seq, err := readOrder(filepath.Join(s.root, "activity-seq"))
		if err != nil {
			return err
		}

		overtaken := false

		if seq != a.order {
			id, err := latestID(s.root)
			if err != nil && !errors.Is(err, ErrNoSession) {
				return err
			}

			if id != "" {
				last, err := readOrder(filepath.Join(s.root, id, "selected"))
				if err != nil {
					return err
				}

				overtaken = last > a.order
				if overtaken && id == s.ID() {
					return nil
				}
			}
		}

		// Readers must see the order and display time of the same activity.
		if err := writePrivateFileAt(s.dir, "selected", a.at, func(w io.Writer) error { _, err := fmt.Fprint(w, a.order); return err }); err != nil {
			return err
		}

		if overtaken {
			return nil
		}

		if seq == a.order {
			linkSelection(s.root, s.dir)
		}

		if err := writePrivate(s.root, "latest", []byte(s.ID())); err != nil {
			if id, _ := latestID(s.root); id != s.ID() {
				return fmt.Errorf("chat %s saved, but selection failed: %w", s.ID(), err)
			}
		}

		return nil
	})
}

// Only a fast-path hint: on filesystems without hard links, readers scan
// markers. Never modify a shared inode; reservations always replace it.
// Both the session and project are locked by the caller.
func linkSelection(root, dir string) {
	tmp := filepath.Join(dir, ".activity-link")
	if err := os.Link(filepath.Join(dir, "selected"), tmp); err != nil {
		return
	}
	defer func() { _ = os.Remove(tmp) }()

	_ = os.Rename(tmp, filepath.Join(root, "activity-seq"))
}
