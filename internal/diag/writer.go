// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package diag

import (
	"io"
	"sync"
)

// Writer serializes JSONL events to a caller-owned stream. It is installed
// only by a development build with an explicit observer.
type Writer struct {
	mu sync.Mutex
	w  io.Writer
}

func NewWriter(w io.Writer) *Writer { return &Writer{w: w} }

func (w *Writer) Write(e Event) {
	if w == nil || w.w == nil {
		return
	}

	line := Line(e)
	if line == "" {
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	_, _ = io.WriteString(w.w, line+"\n")
}
