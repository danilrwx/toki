// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunSuccessAndError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()

	var out, errOut bytes.Buffer
	if err := run(t.Context(), []string{"--help"}, "dev", in, &out, &errOut); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "Terminal coding agent") || errOut.Len() != 0 {
		t.Fatal(out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()

	if err := run(t.Context(), []string{"--not-a-flag"}, "dev", in, &out, &errOut); err == nil {
		t.Fatal("invalid flag accepted")
	}
}

func TestMainError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	oldArgs := append([]string(nil), os.Args...)

	os.Args = []string{"tk", "--not-a-flag"}
	defer func() { os.Args = oldArgs }()

	sink, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sink.Close() }()

	oldErr := os.Stderr

	os.Stderr = sink
	defer func() { os.Stderr = oldErr }()

	oldExit := exitProcess
	code := 0

	exitProcess = func(c int) { code = c }
	defer func() { exitProcess = oldExit }()

	main()

	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
}

func TestMainHelp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	oldArgs := append([]string(nil), os.Args...)

	os.Args = []string{"tk", "--help"}
	defer func() { os.Args = oldArgs }()

	sink, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sink.Close() }()

	oldOut := os.Stdout

	os.Stdout = sink
	defer func() { os.Stdout = oldOut }()

	main()
}
