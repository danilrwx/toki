// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/filelock"
)

const ibisScoreFile = "ibis-best"

// IbisBest reads the local high score. A missing or malformed file counts as zero.
func (cfg File) IbisBest() int {
	dir := cfg.Paths.Config

	if dir == "" {
		return 0
	}

	f, err := os.Open(filepath.Join(dir, ibisScoreFile))
	if err != nil {
		return 0
	}

	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, 32))
	if err != nil || len(data) == 32 {
		return 0
	}

	score, _ := strconv.Atoi(strings.TrimSpace(string(data)))

	return max(0, score)
}

// Keep the maximum even when several Toki processes end a run at once.
func (cfg File) SaveIbisBest(ctx context.Context, score int) (int, bool) {
	dir := cfg.Paths.Config
	if dir == "" || os.MkdirAll(dir, 0o700) != nil {
		return score, false
	}

	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()

	best, fresh := score, false
	_ = filelock.WithDir(ctx, dir, func() error {
		if previous := cfg.IbisBest(); previous >= score {
			best = previous
			return nil
		}

		f, err := os.CreateTemp(dir, ".ibis-*")
		if err != nil {
			return err
		}

		defer func() { _ = os.Remove(f.Name()) }()

		_, err = fmt.Fprintln(f, score)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}

		if err := os.Rename(f.Name(), filepath.Join(dir, ibisScoreFile)); err != nil {
			return err
		}

		fresh = true

		return nil
	})

	return best, fresh
}
