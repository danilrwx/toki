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

// Package auth stores Toki credentials separately from prompts and configuration.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/danilrwx/toki/internal/filelock"
)

const (
	OpenAI = "https://api.openai.com/v1"
	Codex  = "https://chatgpt.com/backend-api/codex"
)

type credential struct {
	Access  string `json:"access"`
	Refresh string `json:"refresh,omitempty"`
	Client  string `json:"client,omitempty"`
	Expires int64  `json:"expires,omitempty"`
}

// Bind keys to both the named profile and its exact API prefix. Never send a
// saved key to a new host after a configuration change.
type Profile struct {
	OpenURL         func(context.Context, string)
	now             func() time.Time
	Dir             string
	Transport       http.RoundTripper
	Name, Base, Env string
	ChatGPT         bool
}

func (p Profile) clock() time.Time {
	if p.now != nil {
		return p.now()
	}

	return time.Now()
}

func (p Profile) path() (string, error) {
	dir := p.Dir
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}

		dir = filepath.Join(home, ".config", "toki", "auth")
	}

	id := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%t", p.Name, p.Base, p.Env, p.ChatGPT))

	return filepath.Join(dir, fmt.Sprintf("%x.json", id)), nil
}

func read(path string) (credential, error) {
	var c credential

	data, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}

	if json.Unmarshal(data, &c) != nil || c.Access == "" {
		return c, errors.New("invalid saved credential; log in again")
	}

	return c, nil
}

func save(path string, v any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".auth-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()

	if err := errors.Join(json.NewEncoder(f).Encode(v), f.Close()); err != nil {
		return err
	}

	return os.Rename(f.Name(), path)
}

// Serialize refresh-token rotation and logout across terminal sessions.
func (p Profile) locked(fn func(string) error) error {
	return p.lockedContext(context.Background(), fn)
}

func (p Profile) lockedContext(ctx context.Context, fn func(string) error) error {
	path, err := p.path()
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	return filelock.WithDir(ctx, dir, func() error { return fn(path) })
}

func (p Profile) Logout() error {
	return p.locked(func(path string) error {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		return err
	})
}

func (p Profile) SaveKey(key string) error {
	if p.ChatGPT || key == "" {
		return errors.New("expected a non-empty API key")
	}

	return p.locked(func(path string) error { return save(path, credential{Access: key}) })
}

func (p Profile) Token(ctx context.Context) (string, error) {
	return p.token(ctx, p.tokenEndpoint())
}

func (p Profile) token(ctx context.Context, endpoint string) (string, error) {
	if !p.ChatGPT {
		if key := os.Getenv(p.Env); key != "" || p.Name == "" {
			return key, nil
		}
	} else if !p.validOpenAIBase() {
		return "", errors.New("ChatGPT requires the OpenAI API endpoint")
	}

	path, err := p.path()
	if err != nil {
		return "", err
	}

	c, err := read(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return "", err
	}

	if !p.ChatGPT || p.clock().Add(3*time.Minute).Unix() < c.Expires {
		return c.Access, nil
	}

	return p.refresh(ctx, endpoint, "")
}

// RefreshRejected rotates only the ChatGPT credential rejected by the server.
// A different stored access token means another session already refreshed it.
func (p Profile) RefreshRejected(ctx context.Context, rejected string) (string, error) {
	if !p.ChatGPT || !p.validOpenAIBase() || rejected == "" {
		return "", errors.New("invalid ChatGPT refresh request")
	}

	return p.refresh(ctx, p.tokenEndpoint(), rejected)
}

func (p Profile) refresh(ctx context.Context, endpoint, rejected string) (string, error) {
	var c credential

	err := p.lockedContext(ctx, func(path string) error {
		current, err := read(path)
		if err != nil {
			return err
		}

		if (rejected == "" || current.Access != rejected) && current.Expires > p.clock().Add(3*time.Minute).Unix() {
			c = current
			return nil
		}

		if current.Client == "" || current.Refresh == "" {
			return errors.New("incomplete ChatGPT credentials; log in again")
		}

		c, err = p.exchange(ctx, endpoint, url.Values{"grant_type": {"refresh_token"}, "client_id": {current.Client}, "refresh_token": {current.Refresh}})
		if err != nil {
			return err
		}

		if p.Base == Codex {
			oldID, oldErr := CodexAccountID(current.Access)

			newID, newErr := CodexAccountID(c.Access)
			if oldErr != nil || newErr != nil || oldID != newID {
				return errors.New("OpenAI Codex account changed; log in again")
			}
		}

		return save(path, c)
	})
	if err != nil {
		return "", err
	}

	return c.Access, nil
}

// Saved is a local presence check, not a token refresh or entitlement check.
func (p Profile) Saved() bool {
	path, err := p.path()
	if err != nil {
		return false
	}

	info, err := os.Lstat(path)

	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}
