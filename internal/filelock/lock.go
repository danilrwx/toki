// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

// Package filelock bounds waits for short cross-process transactions.
package filelock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// WithDir serializes updates to files replaced by rename in dir. The deadline
// applies only to lock acquisition, never to a partially completed transaction.
func WithDir(ctx context.Context, dir string, update func() error) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	for {
		if err := wait.Err(); err != nil {
			return fmt.Errorf("wait for directory lock: %w", err)
		}

		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}

		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}

		select {
		case <-wait.Done():
			return fmt.Errorf("wait for directory lock: %w", wait.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}

	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()

	return update()
}
