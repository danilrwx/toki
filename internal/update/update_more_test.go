// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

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
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStableAndQuiet(t *testing.T) {
	for _, v := range []string{"v0.6.6", "v1.0.0"} {
		if !Stable(v) {
			t.Fatalf("%s must be stable", v)
		}
	}

	for _, v := range []string{"dev", "v1.0.0-rc.1", "1.0.0", ""} {
		if Stable(v) {
			t.Fatalf("%s must not be stable", v)
		}
	}

	for _, err := range []error{context.Canceled, context.DeadlineExceeded, &url.Error{Op: "Get", URL: "https://fixture", Err: errors.New("x")}, syscall.EWOULDBLOCK} {
		if !Quiet(err) {
			t.Fatalf("%v must be quiet", err)
		}
	}

	for _, err := range []error{errors.New("http"), syscall.ECONNREFUSED} {
		if Quiet(err) {
			t.Fatalf("%v must not be quiet", err)
		}
	}

	old := releaseKey
	releaseKey = "fixture"

	if !CanInstall() {
		t.Fatal("release key not detected")
	}

	releaseKey = old
	if CanInstall() != (old != "") {
		t.Fatal("release key restore failed")
	}
}

func TestRunRejectsUnsafeBuilds(t *testing.T) {
	if _, err := Run(t.Context(), "dev", false, nil); err == nil || !strings.Contains(err.Error(), "stable") {
		t.Fatal(err)
	}
	// The test binary is not named tk, so no replacement may happen.
	_, err := Run(t.Context(), "v0.6.6", false, nil)
	if err == nil || !strings.Contains(err.Error(), "renamed executable") {
		t.Fatal("renamed executable accepted", err)
	}
}

func TestFetchLimitsStatusAndRedirects(t *testing.T) {
	if _, err := (updater{}).fetch(t.Context(), "https://bad\nhost", 10); err == nil {
		t.Fatal("invalid URL accepted")
	}

	if _, err := (updater{transport: transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}).fetch(t.Context(), "https://example.invalid/x", 10); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatal(err)
	}

	if _, err := (updater{transport: transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("12345"))}, nil
	})}).fetch(t.Context(), "https://example.invalid/x", 4); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatal(err)
	}

	// Redirects to an untrusted host are never followed.
	if _, err := (updater{transport: transport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://evil.invalid/x"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}).fetch(t.Context(), "https://example.invalid/x", 10); err == nil || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatal("cross-host redirect followed", err)
	}

	// An allowlisted asset redirect is followed.
	calls := 0

	data, err := (updater{transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://release-assets.githubusercontent.com/asset"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		}

		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})}).fetch(t.Context(), "https://example.invalid/x", 10)
	if err != nil || string(data) != "ok" || calls != 2 {
		t.Fatal(string(data), err, calls)
	}
}

type updateFixture struct {
	t       *testing.T
	dir     string
	path    string
	asset   string
	archive []byte
	pub     ed25519.PublicKey
	priv    ed25519.PrivateKey
	key     string
	tag     string
}

func newUpdateFixture(t *testing.T) *updateFixture {
	t.Helper()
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

	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}

	return &updateFixture{
		t: t, dir: dir, path: path, asset: "toki_" + runtime.GOOS + "_" + arch + ".tar.gz",
		archive: buf.Bytes(), pub: pub, priv: priv, key: hex.EncodeToString(pub), tag: "v0.10.0",
	}
}

func (f *updateFixture) response(mutate func(url string) (int, string)) updater {
	return updater{transport: transport(func(r *http.Request) (*http.Response, error) {
		status, body := mutate(r.URL.String())
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func (f *updateFixture) release(extra string) string {
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(f.archive))
	return fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":%q,"digest":%q}]%s}`, f.tag, f.asset, digest, extra)
}

func TestInstallFailureBranches(t *testing.T) {
	f := newUpdateFixture(t)

	u := f.response(func(u string) (int, string) { return 400, "SECRET-SERVER-TEXT" })
	if _, err := u.install(t.Context(), "v0.9.0", filepath.Join(f.dir, "missing"), f.key); err == nil {
		t.Fatal("missing executable accepted")
	}

	if err := os.WriteFile(filepath.Join(f.dir, "notexec"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// empty release response is invalid JSON.
	if _, err := u.install(t.Context(), "v0.9.0", filepath.Join(f.dir, "notexec"), f.key); err == nil {
		t.Fatal("malformed release accepted")
	}

	base := func(body string) updater {
		return f.response(func(string) (int, string) { return 200, body })
	}
	for _, body := range []string{
		f.release(`,"draft":true`), f.release(`,"prerelease":true`),
		strings.Replace(f.release(""), f.tag, "dev", 1), `{bad`,
	} {
		path := filepath.Join(f.dir, "bad-release")
		if err := os.WriteFile(path, []byte("old"), 0o700); err != nil {
			t.Fatal(err)
		}

		if _, err := base(body).install(t.Context(), "v0.9.0", path, f.key); err == nil || strings.Contains(err.Error(), "SECRET-SERVER-TEXT") {
			t.Fatalf("invalid release accepted %q: %v", body, err)
		}
	}

	path := filepath.Join(f.dir, "case")
	if err := os.WriteFile(path, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"zz", "abcd", strings.Repeat("a", 63)} {
		if _, err := base(f.release("")).install(t.Context(), "v0.9.0", path, key); err == nil || !strings.Contains(err.Error(), "verification key") {
			t.Fatalf("invalid key %q accepted: %v", key, err)
		}
	}

	noAsset := fmt.Sprintf(`{"tag_name":%q,"assets":[]}`, f.tag)
	if _, err := base(noAsset).install(t.Context(), "v0.9.0", path, f.key); err == nil || !strings.Contains(err.Error(), "no verified release") {
		t.Fatal(err)
	}

	// Equal or older version returns without downloading.
	u = f.response(func(string) (int, string) { return 200, f.release("") })
	if tag, err := u.install(t.Context(), f.tag, path, f.key); err != nil || tag != "" {
		t.Fatal(tag, err)
	}

	// Release endpoint failure.
	failing := f.response(func(string) (int, string) { return 500, "" })
	if _, err := failing.install(t.Context(), "v0.9.0", path, f.key); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatal(err)
	}
}

func TestInstallSignatureAndDownloadFailures(t *testing.T) {
	f := newUpdateFixture(t)

	path := filepath.Join(f.dir, "tk-case")
	if err := os.WriteFile(path, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}

	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(f.archive))
	assetURL := "https://github.com/danilrwx/toki/releases/download/" + f.tag + "/" + f.asset
	signed := []byte(f.tag + "\n" + f.asset + "\n" + digest + "\n")
	goodSig := ed25519.Sign(f.priv, signed)

	for _, tc := range []struct {
		name string
		url  string
		code int
		body string
		want string
	}{
		{"signature HTTP", assetURL + ".sig", 500, "", "release signature"},
		{"signature too large", assetURL + ".sig", 200, strings.Repeat("x", 65), "too large"},
		{"bad signature", assetURL + ".sig", 200, "short", "signature"},
		{"archive HTTP", assetURL, 500, "", "HTTP 500"},
		{"digest mismatch", assetURL, 200, "tampered", "SHA-256"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := f.response(func(u string) (int, string) {
				switch u {
				case "https://api.github.com/repos/danilrwx/toki/releases/latest":
					return 200, fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":%q,"digest":%q}]}`, f.tag, f.asset, digest)
				case assetURL + ".sig":
					if tc.url == assetURL {
						return 200, string(goodSig)
					}

					return tc.code, tc.body
				case assetURL:
					return tc.code, tc.body
				}

				return 500, ""
			})
			if _, err := u.install(t.Context(), "v0.9.0", path, f.key); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}

	// Corrupt signature for a valid signed payload reaches the verify branch.
	u := f.response(func(u string) (int, string) {
		switch u {
		case "https://api.github.com/repos/danilrwx/toki/releases/latest":
			return 200, fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":%q,"digest":%q}]}`, f.tag, f.asset, digest)
		case assetURL + ".sig":
			bad := append([]byte(nil), goodSig...)
			bad[0] ^= 0xff

			return 200, string(bad)
		}

		return 200, string(f.archive)
	})
	if _, err := u.install(t.Context(), "v0.9.0", path, f.key); err == nil || !strings.Contains(err.Error(), "invalid release signature") {
		t.Fatal(err)
	}

	// Locked executable is refused.
	fd, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fd.Close() }()

	if err := syscall.Flock(int(fd.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}

	if _, err := u.install(t.Context(), "v0.9.0", path, f.key); err == nil {
		t.Fatal("locked executable replaced")
	}
}

func TestReplaceRejectsUnsafeArchives(t *testing.T) {
	f := newUpdateFixture(t)

	info, err := os.Stat(f.path)
	if err != nil {
		t.Fatal(err)
	}

	for _, raw := range [][]byte{[]byte("not gzip"), f.archive[:len(f.archive)/2]} {
		if err := replace(t.Context(), f.path, info, raw); err == nil {
			t.Fatal("corrupt archive accepted")
		}
	}

	makeArchive := func(name string, mode byte, data []byte) []byte {
		var buf bytes.Buffer

		gz := gzip.NewWriter(&buf)

		tw := tar.NewWriter(gz)
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: mode, Size: int64(len(data)), Mode: 0o755}); err != nil {
			t.Fatal(err)
		}

		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}

		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}

		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}

		return buf.Bytes()
	}
	for _, raw := range [][]byte{
		makeArchive("other", tar.TypeReg, []byte("x")),
		makeArchive("tk", tar.TypeSymlink, nil),
		makeArchive("tk", tar.TypeReg, nil),
		makeArchive("tk", tar.TypeReg, []byte("data"))[:8],
	} {
		if err := replace(t.Context(), f.path, info, raw); err == nil {
			t.Fatal("unsafe archive accepted")
		}
	}

	// An empty directory cannot create the temporary executable.
	readonly := t.TempDir()

	target := filepath.Join(readonly, "tk")
	if err := os.WriteFile(target, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(readonly, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(readonly, 0o700) }()

	tinfo, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}

	if os.Geteuid() != 0 {
		if err := replace(t.Context(), target, tinfo, f.archive); err == nil {
			t.Fatal("replaced in unwritable directory")
		}
	}

	// Context cancellation after extraction leaves the executable untouched.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := replace(ctx, f.path, info, f.archive); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestScheduleErrors(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("HOME", home)

	dir := filepath.Join(home, "toki")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, "last-update-check")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	if finish, err := reserve(); err == nil || finish != nil {
		t.Fatal("directory timestamp accepted")
	}

	_ = os.RemoveAll(path)
	if err := os.WriteFile(path, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A fresh successful timestamp suppresses checks.
	if finish, err := reserve(); err != nil || finish != nil {
		t.Fatal(finish != nil, err)
	}
	// A stale timestamp allows a check.
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	if finish, err := reserve(); err != nil || finish == nil {
		t.Fatal(finish != nil, err)
	} else {
		finish(false)
	}
	// A failed check reserves only one hour.
	recent := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(path, recent, recent); err != nil {
		t.Fatal(err)
	}

	if finish, err := reserve(); err != nil || finish == nil {
		t.Fatal(finish != nil, err)
	} else {
		finish(true)
	}
}
