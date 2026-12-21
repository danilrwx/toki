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

// Package update installs stable Toki releases from GitHub.
package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/mod/semver"
)

const repo = "danilrwx/toki"

func Stable(v string) bool { return v != "" && semver.Canonical(v) == v && semver.Prerelease(v) == "" }

// Only the release packaging step embeds this trust anchor. A version string
// alone must never authorize replacing a Go install or a distro build.
var releaseKey string

func CanInstall() bool { return releaseKey != "" }

// A transient network failure should not interrupt an interactive chat.
func Quiet(err error) bool {
	var network *url.Error
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) || errors.Is(err, syscall.EWOULDBLOCK)
}

// Run returns the newer tag, if any. Without a pinned key this is check-only.
func Run(ctx context.Context, version string, auto bool, tr http.RoundTripper) (tag string, err error) {
	if !Stable(version) {
		return "", errors.New("only stable builds can self-update; use go install github.com/danilrwx/toki/cmd/tk@latest")
	}

	path, err := os.Executable()
	if err != nil {
		return "", err
	}

	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}

	if filepath.Base(path) != "tk" {
		return "", errors.New("refusing to replace a renamed executable")
	}

	if auto {
		finish, reserveErr := reserve()
		if reserveErr != nil || finish == nil {
			return "", reserveErr
		}
		defer func() { finish(err == nil) }()
	}

	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	return updater{transport: tr}.install(ctx, version, path, releaseKey)
}

// A failed or interrupted check reserves one hour. Only a successful check
// earns the full day. Hold the lock throughout to serialize concurrent starts.
func reserve() (func(bool), error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}

	dir := filepath.Join(root, "toki")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	f, err := os.OpenFile(filepath.Join(dir, "last-update-check"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, err
	}

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, errors.New("invalid update timestamp file")
	}

	var status [1]byte
	if n, _ := f.ReadAt(status[:], 0); n == 1 {
		delay := time.Hour
		if status[0] == '1' {
			delay = 24 * time.Hour
		}

		if time.Since(info.ModTime()) < delay {
			_ = f.Close()
			return nil, nil
		}
	}

	if _, err := f.WriteAt([]byte("0"), 0); err != nil {
		_ = f.Close()
		return nil, err
	}

	return func(success bool) {
		if success {
			_, _ = f.WriteAt([]byte("1"), 0)
		}

		_ = f.Close()
	}, nil
}

type updater struct{ transport http.RoundTripper }

func (u updater) fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	client := http.Client{Transport: u.transport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 4 || r.URL.Scheme != "https" || r.URL.Host != "release-assets.githubusercontent.com" {
			return http.ErrUseLastResponse
		}

		return nil
	}}

	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub update: HTTP %d", res.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("release download too large")
	}

	return data, err
}

func (u updater) install(ctx context.Context, version, path, key string) (string, error) {
	current, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = current.Close() }()

	if err := syscall.Flock(int(current.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return "", err
	}

	info, err := current.Stat()
	if err != nil {
		return "", err
	}

	data, err := u.fetch(ctx, "https://api.github.com/repos/"+repo+"/releases/latest", 1<<20)
	if err != nil {
		return "", err
	}

	var release struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []struct{ Name, Digest string }
	}
	if json.Unmarshal(data, &release) != nil || release.Draft || release.Prerelease || !Stable(release.Tag) {
		return "", errors.New("invalid stable release")
	}

	if semver.Compare(release.Tag, version) <= 0 {
		return "", nil
	}

	if key == "" {
		return release.Tag, nil
	}

	pub, err := hex.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return "", errors.New("invalid release verification key")
	}

	arch := runtime.GOARCH
	if arch == "arm" {
		arch = "armv7"
	}

	archive := "toki_" + runtime.GOOS + "_" + arch + ".tar.gz"

	var digest string

	for _, asset := range release.Assets {
		if asset.Name == archive {
			digest = asset.Digest
			break
		}
	}

	if digest == "" {
		return "", fmt.Errorf("no verified release for %s", archive)
	}

	base := "https://github.com/" + repo + "/releases/download/" + release.Tag + "/" + archive

	signature, err := u.fetch(ctx, base+".sig", ed25519.SignatureSize)
	if err != nil {
		return "", fmt.Errorf("release signature: %w", err)
	}
	// Bind the checksum to the version and platform to prevent substitution.
	signed := []byte(release.Tag + "\n" + archive + "\n" + digest + "\n")
	if !ed25519.Verify(pub, signed, signature) {
		return "", errors.New("invalid release signature")
	}

	raw, err := u.fetch(ctx, base, 64<<20)
	if err != nil {
		return "", err
	}

	if digest != fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) {
		return "", errors.New("release SHA-256 mismatch")
	}

	if err := replace(ctx, path, info, raw); err != nil {
		return "", err
	}

	return release.Tag, nil
}

// Extract only the expected regular file, never a path supplied by the archive.
func replace(ctx context.Context, path string, info os.FileInfo, raw []byte) error {
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()

	tr := tar.NewReader(gz)

	h, err := tr.Next()
	if err != nil {
		return err
	}

	if h.Name != "tk" || h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > 128<<20 {
		return errors.New("invalid tk archive")
	}

	f, err := os.CreateTemp(filepath.Dir(path), ".tk-update-*")
	if err != nil {
		return err
	}

	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()

	if _, err := io.CopyN(f, tr, h.Size); err != nil {
		return err
	}

	if err := errors.Join(f.Chmod(info.Mode().Perm()), f.Sync(), f.Close()); err != nil {
		return err
	}

	now, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, now) || info.Mode() != now.Mode() {
		return errors.New("executable changed during update")
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	return os.Rename(f.Name(), path)
}
