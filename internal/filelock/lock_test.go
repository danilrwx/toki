// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package filelock

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestContentionAndRelease(t *testing.T) {
	dir := t.TempDir()
	if err := WithDir(t.Context(), dir, func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		defer cancel()

		return WithDir(ctx, dir, func() error { t.Fatal("concurrent update"); return nil })
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	if err := WithDir(t.Context(), dir, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
}
