// Copyright 2026 Daniil Antoshin
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUpdate(t *testing.T) {
	dir := t.TempDir()

	path := filepath.Join(dir, "tk")
	if err := os.WriteFile(path, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer

	gz := gzip.NewWriter(&buf)

	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "tk", Size: 3, Mode: 0o755}); err != nil {
		t.Fatal(err)
	}

	if _, err := tw.Write([]byte("new")); err != nil {
		t.Fatal(err)
	}

	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}

	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	arch := runtime.GOARCH
	if arch == "arm" {
		arch = "armv7"
	}

	asset := "toki_" + runtime.GOOS + "_" + arch + ".tar.gz"
	old := http.DefaultTransport

	t.Cleanup(func() { http.DefaultTransport = old })

	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}

	key := hex.EncodeToString(pub)
	signed := fmt.Sprintf("v0.10.0\n%s\nsha256:%x\n", asset, sha256.Sum256(buf.Bytes()))
	badSignature := true
	bad := true
	downloads := 0
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		var body string

		switch r.URL.String() {
		case "https://api.github.com/repos/danilrwx/toki/releases/latest":
			body = fmt.Sprintf(`{"tag_name":"v0.10.0","assets":[{"name":"%s","digest":"sha256:%x"}]}`, asset, sha256.Sum256(buf.Bytes()))
		case "https://github.com/danilrwx/toki/releases/download/v0.10.0/" + asset + ".sig":
			msg := signed
			if badSignature {
				msg = "wrong version" + msg
			}

			body = string(ed25519.Sign(priv, []byte(msg)))
		case "https://github.com/danilrwx/toki/releases/download/v0.10.0/" + asset:
			downloads++

			body = buf.String()
			if bad {
				body += "tampered"
			}
		default:
			t.Fatal(r.URL)
		}

		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	for _, version := range []string{"v0.10.0", "v1.0.0"} {
		if tag, err := install(t.Context(), version, path, key); err != nil || tag != "" || downloads != 0 {
			t.Fatal(tag, err)
		}
	}

	if tag, err := install(t.Context(), "v0.9.0", path, ""); err != nil || tag != "v0.10.0" || downloads != 0 {
		t.Fatal("unmanaged builds must only notify", tag, err)
	}

	if _, err := install(t.Context(), "v0.9.0", path, key); err == nil || !strings.Contains(err.Error(), "signature") || downloads != 0 {
		t.Fatal("bad signature accepted", err)
	}

	badSignature = false

	if _, err := install(t.Context(), "v0.9.0", path, key); err == nil {
		t.Fatal("bad digest accepted")
	}

	if v, err := os.ReadFile(path); err != nil || string(v) != "old" {
		t.Fatal("old version lost")
	}

	bad = false

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := replace(ctx, path, info, buf.Bytes()); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled update", err)
	}

	if tag, err := install(t.Context(), "v0.9.0", path, key); err != nil || tag != "v0.10.0" {
		t.Fatal(tag, err)
	}

	if v, err := os.ReadFile(path); err != nil || string(v) != "new" {
		t.Fatal("new binary missing")
	}

	after, err := os.Stat(path)
	if err != nil || after.Mode().Perm() != info.Mode().Perm() {
		t.Fatal("permissions changed", err)
	}

	if err := replace(t.Context(), path, info, buf.Bytes()); err == nil {
		t.Fatal("overwrote a new install")
	}
}

func TestSchedule(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("HOME", home)

	check := func(want, success bool) {
		t.Helper()

		finish, err := reserve()
		if err != nil || (finish != nil) != want {
			t.Fatal("unexpected schedule", err, want)
		}

		if finish != nil {
			finish(success)
		}
	}
	age := func(hours int) {
		t.Helper()

		at := time.Now().Add(-time.Duration(hours) * time.Hour)
		if err := os.Chtimes(filepath.Join(home, "toki", "last-update-check"), at, at); err != nil {
			t.Fatal(err)
		}
	}

	check(true, false)
	check(false, false)
	age(2)
	check(true, true)
	age(2)
	check(false, true)
	age(25)
	check(true, true)

	for _, v := range []string{"dev", "v1.2.3-beta", "v1.2.3/../other", ""} {
		if Stable(v) {
			t.Fatal(v)
		}
	}
}
