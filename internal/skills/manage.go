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

package skills

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const metadata = ".toki.json"

type Metadata struct {
	Source string `json:"source"`
	Commit string `json:"commit"`
	Digest string `json:"digest"`
}

// Store local paths independently of the working directory. Never persist URL credentials.
func source(repo string) (string, error) {
	repo = strings.TrimPrefix(repo, "git:")
	if repo == "" || strings.ContainsAny(repo, "\r\n\x1b") {
		return "", errors.New("invalid skill source")
	}

	if strings.Contains(repo, "://") {
		u, err := url.Parse(repo)
		if err != nil || u.RawQuery != "" || u.Fragment != "" || u.User != nil && (u.Scheme != "ssh" || strings.Contains(u.User.String(), ":")) {
			return "", errors.New("use a Git URL without embedded credentials or query parameters")
		}

		return repo, nil
	}

	if host, _, ok := strings.Cut(repo, ":"); ok && !strings.Contains(host, "/") {
		return repo, nil
	}

	return filepath.Abs(repo)
}

func digest(dir string) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if path == metadata {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported skill file: %s", path)
		}

		fmt.Fprintf(h, "%q %o\n", path, info.Mode())

		if info.IsDir() {
			return nil
		}

		fmt.Fprintf(h, "%d\n", info.Size())

		f, err := os.Open(filepath.Join(dir, path))
		if err != nil {
			return err
		}

		defer func() { _ = f.Close() }()

		_, err = io.Copy(h, f)

		return err
	})

	return fmt.Sprintf("%x", h.Sum(nil)), err
}

func record(dir, repo, commit string) error {
	sum, err := digest(dir)
	if err != nil {
		return err
	}

	f, err := os.OpenFile(filepath.Join(dir, metadata), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	err = json.NewEncoder(f).Encode(Metadata{Source: repo, Commit: commit, Digest: sum})

	return errors.Join(err, f.Close())
}

func Info(root, name string) (Metadata, error) {
	var m Metadata
	if !namePattern.MatchString(name) {
		return m, fmt.Errorf("invalid skill name: %q", name)
	}

	dir := filepath.Join(root, name)
	if err := directory(dir); err != nil {
		return m, err
	}

	path := filepath.Join(dir, metadata)
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return m, fmt.Errorf("%s: no installation record; move it aside and reinstall", name)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}

	if json.Unmarshal(data, &m) != nil || m.Source == "" || m.Commit == "" || m.Digest == "" {
		return m, fmt.Errorf("%s: invalid installation record", name)
	}

	return m, nil
}

func checked(root, name string) (Metadata, error) {
	m, err := Info(root, name)
	if err != nil {
		return m, err
	}

	sum, err := digest(filepath.Join(root, name))
	if err != nil {
		return m, err
	}

	if sum != m.Digest {
		return m, fmt.Errorf("%s: local changes; back up or restore before continuing", name)
	}

	return m, nil
}

func (inst Installer) Update(ctx context.Context, root string, names []string) ([]string, error) {
	if len(names) == 0 {
		all, err := List(root)
		if err != nil {
			return nil, err
		}

		for _, name := range all {
			if _, err := os.Lstat(filepath.Join(root, name, metadata)); !os.IsNotExist(err) {
				names = append(names, name)
			}
		}
	}

	if len(names) == 0 {
		return nil, nil
	}

	groups := make(map[string][]string)

	for _, name := range names {
		m, err := checked(root, name)
		if err != nil {
			return nil, err
		}

		groups[m.Source] = append(groups[m.Source], name)
	}

	next, err := os.MkdirTemp(root, ".update-")
	if err != nil {
		return nil, err
	}

	defer func() { _ = os.RemoveAll(next) }()

	for repo, group := range groups {
		if _, err := inst.Install(ctx, next, repo, group); err != nil {
			return nil, err
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return replace(root, next, names)
}

func Remove(root string, names []string) ([]string, error) { return replace(root, "", names) }

// Keep the previous directory on the same filesystem until its replacement is in place.
func replace(root, next string, names []string) ([]string, error) {
	seen := make(map[string]bool)
	for _, name := range names {
		if seen[name] {
			return nil, fmt.Errorf("duplicate skill: %s", name)
		}

		seen[name] = true
		if _, err := checked(root, name); err != nil {
			return nil, err
		}
	}

	backup, err := os.MkdirTemp(root, ".backup-")
	if err != nil {
		return nil, err
	}

	for i, name := range names {
		dir, old := filepath.Join(root, name), filepath.Join(backup, name)
		if err := os.Rename(dir, old); err != nil {
			return names[:i], err
		}

		if next != "" {
			if err := os.Rename(filepath.Join(next, name), dir); err != nil {
				return names[:i], errors.Join(err, os.Rename(old, dir))
			}
		}
	}

	return names, os.RemoveAll(backup)
}
