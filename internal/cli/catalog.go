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

package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	catalogTTL   = 24 * time.Hour
	catalogLimit = 4 << 20
)

func (p provider) cachePath(name string) (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}

	key, err := p.profile(name).Token(context.Background())
	if err != nil {
		return "", err
	}

	scope := strings.Join([]string{name, p.API, p.BaseURL, p.Auth, p.KeyEnv, key}, "\x00")

	return filepath.Join(root, "toki", "models", fmt.Sprintf("%x.json", sha256.Sum256([]byte(scope)))), nil
}

func cachedIDs(path string) ([]string, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > catalogLimit {
		return nil, false
	}

	data, err := os.ReadFile(path)

	var ids []string
	if err != nil || json.Unmarshal(data, &ids) != nil {
		return nil, false
	}

	for _, id := range ids {
		if !validModelID(id) {
			return nil, false
		}
	}

	age := time.Since(info.ModTime())

	return ids, age >= 0 && age < catalogTTL
}

func saveIDs(path string, ids []string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	f, err := os.CreateTemp(dir, ".models-")
	if err != nil {
		return err
	}

	defer func() { _ = os.Remove(f.Name()) }()

	if err := errors.Join(json.NewEncoder(f).Encode(ids), f.Close()); err != nil {
		return err
	}

	return os.Rename(f.Name(), path)
}

var (
	errDenied    = errors.New("catalog access denied")
	errTemporary = errors.New("catalog temporarily unavailable")
)

func (p provider) fetchIDs(ctx context.Context, name string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.BaseURL+"/models", nil)
	if err != nil {
		return nil, err
	}

	if p.Auth == "bearer" {
		key, err := p.profile(name).Token(ctx)
		if err != nil {
			return nil, err
		}

		if key == "" {
			return nil, fmt.Errorf("missing API key: %s", p.KeyEnv)
		}

		req.Header.Set("Authorization", "Bearer "+key)
	}

	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errTemporary, err)
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode >= 500 || res.StatusCode == 429 {
		return nil, fmt.Errorf("%w: HTTP %d", errTemporary, res.StatusCode)
	}

	if res.StatusCode == 401 || res.StatusCode == 403 {
		return nil, fmt.Errorf("%w: HTTP %d", errDenied, res.StatusCode)
	}

	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("model catalog: HTTP %d", res.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(res.Body, catalogLimit+1))
	if err != nil {
		return nil, err
	}

	var list struct {
		Data []struct{ ID string } `json:"data"`
	}
	if len(data) > catalogLimit || json.Unmarshal(data, &list) != nil || list.Data == nil {
		return nil, errors.New("invalid or oversized model catalog")
	}

	ids := make([]string, 0, len(list.Data))
	for _, item := range list.Data {
		if !validModelID(item.ID) {
			return nil, errors.New("invalid catalog model ID")
		}

		ids = append(ids, item.ID)
	}

	slices.Sort(ids)

	return slices.Compact(ids), nil
}

func (cfg configFile) loadCatalogs() {
	for name, p := range cfg.Providers {
		if p.status(name) == "" {
			continue
		}

		cfg.addIDs(name, p.starters)

		if p.Discovery {
			path, err := p.cachePath(name)
			if err == nil {
				ids, _ := cachedIDs(path)
				cfg.addIDs(name, ids)
			}
		}
	}
}

func (cfg configFile) addIDs(name string, ids []string) {
	for _, id := range ids {
		ref := name + "/" + id
		cfg.Models[ref] = cfg.Providers[name].model(name, id)
	}
}

func (cfg configFile) catalog(ctx context.Context, args []string, out, log io.Writer) error {
	if args[0] == "providers" {
		if len(args) != 1 {
			return errors.New("usage: tk providers")
		}

		if len(cfg.Providers) == 0 {
			fmt.Fprintln(log, "No named providers. Use tk models for legacy entries or add providers: to your config.")
		}

		for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
			p := cfg.Providers[name]
			fmt.Fprintln(out, strings.TrimSpace(fmt.Sprintf("%s\t%s\t%s\t%s", name, p.API, p.Auth, p.status(name))))
		}

		return nil
	}

	refresh := args[len(args)-1] == "--refresh"
	if refresh {
		args = args[:len(args)-1]
	}

	if len(args) > 2 || refresh && len(args) != 2 {
		return errors.New("usage: tk models [provider [--refresh]]")
	}

	name := ""

	if len(args) == 1 {
		cfg.loadCatalogs()
	} else {
		name = args[1]

		p, ok := cfg.Providers[name]
		if !ok {
			return fmt.Errorf("unknown provider: %q", name)
		}

		if refresh && !p.Discovery {
			return fmt.Errorf("discovery disabled for %s", name)
		}

		if !refresh && (!p.Discovery || len(p.starters) > 0 && p.status(name) == "") {
			cfg.addIDs(name, p.starters)
		} else if p.Discovery {
			ids, err := p.listIDs(ctx, name, refresh, log)
			if err != nil {
				return err
			}

			cfg.addIDs(name, ids)
		}
	}

	for _, alias := range slices.Sorted(maps.Keys(cfg.Models)) {
		m := cfg.Models[alias]
		if m.ID == "YOUR_MODEL_ID" || name != "" && m.Provider != name {
			continue
		}

		target := m.ID
		if m.Provider != "" {
			target = m.Provider + "/" + m.ID
		}

		if target == alias {
			fmt.Fprintln(out, alias)
		} else {
			fmt.Fprintf(out, "%s\t%s\n", alias, target)
		}
	}

	return nil
}

func (p provider) listIDs(ctx context.Context, name string, refresh bool, log io.Writer) ([]string, error) {
	path, err := p.cachePath(name)
	if err != nil {
		return nil, err
	}

	ids, fresh := cachedIDs(path)
	if fresh && !refresh {
		return ids, nil
	}

	updated, err := p.fetchIDs(ctx, name)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		if errors.Is(err, errTemporary) && ids != nil {
			fmt.Fprintln(log, "warning: using cached model IDs:", err)
			return ids, nil
		}

		if errors.Is(err, errDenied) {
			_ = os.Remove(path)
		}

		return nil, err
	}

	if err := saveIDs(path, updated); err != nil {
		fmt.Fprintln(log, "warning: cannot save model catalog:", err)
	}

	return updated, nil
}
