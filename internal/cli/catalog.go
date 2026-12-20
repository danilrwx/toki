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
	"bytes"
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

	"github.com/danilrwx/toki/internal/agent"
)

const (
	catalogTTL   = 24 * time.Hour
	catalogLimit = 4 << 20
)

func (p provider) cachePath(name string) (string, error) {
	root := p.cacheDir
	if root == "" {
		var err error

		root, err = os.UserCacheDir()
		if err != nil {
			return "", err
		}
	}

	key, err := p.profile(name).Token(context.Background())
	if err != nil {
		return "", err
	}

	scope := strings.Join([]string{name, p.API, p.BaseURL, p.Auth, p.KeyEnv, key}, "\x00")

	return filepath.Join(root, "toki", "models", fmt.Sprintf("%x.json", sha256.Sum256([]byte(scope)))), nil
}

// Keep only the public model ID and explicit window and price metadata, never the
// provider's full catalog response. Old ID-only caches stay readable.
type modelCatalog struct {
	IDs     []string                 `json:"ids"`
	Windows map[string]int           `json:"windows,omitempty"`
	Prices  map[string]*agent.Prices `json:"prices,omitempty"`
}

func cachedCatalog(path string) (*modelCatalog, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > catalogLimit {
		return nil, false
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}

	var catalog modelCatalog
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
		err = json.Unmarshal(data, &catalog.IDs)
	} else {
		err = json.Unmarshal(data, &catalog)
	}

	if err != nil || catalog.IDs == nil {
		return nil, false
	}

	for _, id := range catalog.IDs {
		if !validModelID(id) {
			return nil, false
		}
	}

	age := time.Since(info.ModTime())

	return &catalog, age >= 0 && age < catalogTTL
}

func saveCatalog(path string, catalog *modelCatalog) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	f, err := os.CreateTemp(dir, ".models-")
	if err != nil {
		return err
	}

	defer func() { _ = os.Remove(f.Name()) }()

	var data any = catalog
	if len(catalog.Windows) == 0 && len(catalog.Prices) == 0 {
		data = catalog.IDs
	}

	if err := errors.Join(json.NewEncoder(f).Encode(data), f.Close()); err != nil {
		return err
	}

	return os.Rename(f.Name(), path)
}

var (
	errDenied    = errors.New("catalog access denied")
	errTemporary = errors.New("catalog temporarily unavailable")
)

func (p provider) fetchCatalog(ctx context.Context, name string) (*modelCatalog, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.BaseURL+"/models", nil)
	if err != nil {
		return nil, err
	}

	if p.Auth == "bearer" || p.Auth == "x-api-key" {
		key, err := p.profile(name).Token(ctx)
		if err != nil {
			return nil, err
		}

		if key == "" {
			return nil, fmt.Errorf("missing API key: %s", p.KeyEnv)
		}

		if p.Auth == "x-api-key" {
			req.Header.Set("X-API-Key", key)
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}

	if p.API == anthropicAPI {
		req.Header.Set("Anthropic-Version", agent.AnthropicVersion)
	}

	client := http.Client{Transport: p.transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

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
		Data []struct {
			ID      string
			Window  json.RawMessage `json:"context_window"`
			Length  json.RawMessage `json:"context_length"`
			Pricing json.RawMessage `json:"pricing"`
		} `json:"data"`
	}
	if len(data) > catalogLimit || json.Unmarshal(data, &list) != nil || list.Data == nil {
		return nil, errors.New("invalid or oversized model catalog")
	}

	ids := make([]string, 0, len(list.Data))
	windows := make(map[string]int)
	prices := make(map[string]*agent.Prices)

	for _, item := range list.Data {
		if !validModelID(item.ID) {
			return nil, errors.New("invalid catalog model ID")
		}

		ids = append(ids, item.ID)
		if price := catalogPrices(item.Pricing, p.BaseURL == "https://openrouter.ai/api/v1"); price != nil {
			prices[item.ID] = price
		}

		for _, raw := range []json.RawMessage{item.Window, item.Length} {
			var n int
			if len(raw) > 0 && json.Unmarshal(raw, &n) == nil && n > 0 {
				windows[item.ID] = n
				break
			}
		}
	}

	slices.Sort(ids)

	return &modelCatalog{IDs: slices.Compact(ids), Windows: windows, Prices: prices}, nil
}

func (cfg configFile) loadCatalogs() {
	for name, p := range cfg.Providers {
		if p.status(name) == "" {
			continue
		}

		cfg.addCatalog(name, &modelCatalog{IDs: p.starters})

		if p.Discovery {
			path, err := p.cachePath(name)
			if err == nil {
				catalog, fresh := cachedCatalog(path)
				if catalog != nil {
					if !fresh {
						catalog.Windows = nil
						catalog.Prices = nil
					}

					cfg.addCatalog(name, catalog)
				}
			}
		}
	}
}

func (cfg configFile) addCatalog(name string, catalog *modelCatalog) {
	p := cfg.Providers[name]
	for _, id := range catalog.IDs {
		ref := name + "/" + id

		m := p.model(name, id)
		if n := catalog.Windows[id]; n > 0 && m.ContextWindow == 0 {
			m.ContextWindow = n
		}

		if m.Prices == nil {
			m.Prices = catalog.Prices[id]
		}

		cfg.Models[ref] = m
	}

	for alias, ref := range cfg.Aliases {
		if m, ok := cfg.Models[ref]; ok && m.Provider == name {
			cfg.Models[alias] = m
		}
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
			cfg.addCatalog(name, &modelCatalog{IDs: p.starters})
		} else if p.Discovery {
			catalog, err := p.listModels(ctx, name, refresh, log)
			if err != nil {
				return err
			}

			cfg.addCatalog(name, catalog)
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

func (p provider) listModels(ctx context.Context, name string, refresh bool, log io.Writer) (*modelCatalog, error) {
	path, err := p.cachePath(name)
	if err != nil {
		return nil, err
	}

	cached, fresh := cachedCatalog(path)
	if fresh && !refresh {
		return cached, nil
	}

	updated, err := p.fetchCatalog(ctx, name)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		if errors.Is(err, errTemporary) && cached != nil {
			fmt.Fprintln(log, "warning: using cached model IDs:", err)

			if !fresh {
				cached.Prices = nil
				cached.Windows = nil
			}

			return cached, nil
		}

		if errors.Is(err, errDenied) {
			_ = os.Remove(path)
		}

		return nil, err
	}

	if err := saveCatalog(path, updated); err != nil {
		fmt.Fprintln(log, "warning: cannot save model catalog:", err)
	}

	return updated, nil
}

// Print mode does not load every provider catalog. Reuse just the selected
// provider's local cache if it is fresh. No new request is made here.
func (cfg configFile) priceModel(model agent.Model) agent.Model {
	if model.Prices != nil {
		return model
	}

	if p, ok := cfg.Providers[model.Provider]; ok && p.Discovery && p.status(model.Provider) != "" {
		if path, err := p.cachePath(model.Provider); err == nil {
			if catalog, fresh := cachedCatalog(path); fresh && catalog != nil {
				model.Prices = catalog.Prices[model.ID]
			}
		}
	}

	if model.Prices == nil {
		model.Prices = referencePrices(model)
	}

	return model
}
