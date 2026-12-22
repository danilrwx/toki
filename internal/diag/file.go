// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package diag

import (
	"os"
	"path/filepath"
	"sync"
)

// DefaultMaxBytes bounds one active log file. A previous rotated file may also
// exist, so the on-disk ceiling is about twice this value.
const DefaultMaxBytes = 4 << 20

// FileLog appends JSONL records to <cache>/toki/diag.jsonl. It exists only in
// development builds: without -tags tokidebug OpenFileLog returns nil and no
// file or directory is created. Write failures never affect the application.
type FileLog struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

// OpenFileLog opens the diagnostic log under the supplied cache root, which
// the application resolves at its boundary. It returns nil when diagnostics
// are compiled out or the file cannot be opened.
func OpenFileLog(cacheRoot string) *FileLog {
	if !Available || cacheRoot == "" {
		return nil
	}

	dir := filepath.Join(cacheRoot, "toki")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil
	}

	l := &FileLog{path: filepath.Join(dir, "diag.jsonl"), max: DefaultMaxBytes}
	if info, err := os.Stat(l.path); err == nil && info.Size() >= l.max {
		l.rotateFiles()
	}

	if !l.open() {
		return nil
	}

	return l
}

func (l *FileLog) open() bool {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}

	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return false
	}

	l.f, l.size = f, info.Size()

	return true
}

func (l *FileLog) rotateFiles() {
	_ = os.Remove(l.path + ".1")
	_ = os.Rename(l.path, l.path+".1")
}

func (l *FileLog) rotate() {
	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}

	l.rotateFiles()
	l.open()
}

func (l *FileLog) Write(e Event) {
	if l == nil {
		return
	}

	line := Line(e)
	if line == "" {
		return
	}

	record := line + "\n"

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.f == nil {
		return
	}

	if l.size > 0 && l.size+int64(len(record)) > l.max {
		l.rotate()

		if l.f == nil {
			return
		}
	}

	n, err := l.f.WriteString(record)
	if err != nil {
		return
	}

	l.size += int64(n)
}

func (l *FileLog) Close() {
	if l == nil {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}
}

func (l *FileLog) Path() string {
	if l == nil {
		return ""
	}

	return l.path
}
