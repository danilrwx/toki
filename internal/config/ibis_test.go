// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestIbisBestKeepsMaximumAcrossSessions(t *testing.T) {
	cfg := File{Paths: Paths{Config: t.TempDir()}}

	var wg sync.WaitGroup
	for _, score := range []int{8, 25, 11, 2} {
		wg.Go(func() { cfg.SaveIbisBest(t.Context(), score) })
	}

	wg.Wait()

	if best := cfg.IbisBest(); best != 25 {
		t.Fatal("concurrent update lost maximum", best)
	}

	reopened := File{Paths: cfg.Paths}
	if best, record := reopened.SaveIbisBest(t.Context(), 15); best != 25 || record {
		t.Fatal("attempt overwrote persistent record", best, record)
	}

	if err := os.WriteFile(filepath.Join(cfg.Paths.Config, ibisScoreFile), []byte("not a score"), 0o600); err != nil {
		t.Fatal(err)
	}

	if cfg.IbisBest() != 0 {
		t.Fatal("accepted malformed score")
	}
}
