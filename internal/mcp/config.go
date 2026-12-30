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

// Package mcp loads explicitly installed servers and connects only on demand.
package mcp

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Server struct {
	dir         string
	proxy       string
	transport   http.RoundTripper
	authDir     string
	Type        string            `yaml:"type"`
	URL         string            `yaml:"url"`
	Description string            `yaml:"description"`
	Command     string            `yaml:"command"`
	Args        []string          `yaml:"args"`
	Env         map[string]string `yaml:"env"`
	Headers     map[string]string `yaml:"headers"`
	Disabled    bool              `yaml:"disabled"`
	Source      string            `yaml:"-"`
}
type Servers map[string]Server

func (servers Servers) InDirectory(dir string) Servers {
	if dir == "" || len(servers) == 0 {
		return servers
	}

	scoped := make(Servers, len(servers))
	for name, s := range servers {
		s.dir = dir
		scoped[name] = s
	}

	return scoped
}

func (s Server) WithProxy(proxy string, tr http.RoundTripper) Server {
	s.proxy, s.transport = proxy, tr
	return s
}

func (s Server) validate() error {
	if s.Disabled {
		return nil
	}

	if s.Command != "" {
		if s.URL != "" || len(s.Headers) != 0 || s.Type != "" && s.Type != "stdio" {
			return errors.New("expected stdio command, args and env only")
		}

		for key := range s.Env {
			if key == "" || strings.ContainsAny(key, "=\x00") {
				return errors.New("invalid environment key")
			}
		}

		return nil
	}

	u, err := url.Parse(s.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "127.0.0.1") {
		return errors.New("expected HTTPS URL or HTTP on 127.0.0.1")
	}

	if len(s.Args)+len(s.Env) != 0 || s.Type != "" && s.Type != "http" && s.Type != "streamable-http" {
		return errors.New("expected Streamable HTTP URL and headers only")
	}

	return nil
}

func readFile(path string) (Servers, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, fmt.Errorf("%s: expected regular MCP manifest up to 1 MiB", path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg struct {
		Servers Servers `yaml:"servers"`
		MCP     Servers `yaml:"mcpServers"`
	}

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	if (cfg.Servers == nil) == (cfg.MCP == nil) || !errors.Is(dec.Decode(new(any)), io.EOF) {
		return nil, fmt.Errorf("%s: expected one servers or mcpServers mapping", path)
	}

	if cfg.Servers == nil {
		cfg.Servers = cfg.MCP
	}

	for name, s := range cfg.Servers {
		if err := s.validate(); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", path, name, err)
		}
	}

	return cfg.Servers, nil
}

// A native plugin manifest takes precedence over the shared Claude/Pi file.
func Plugin(dir string) (Servers, string, error) {
	for _, file := range []string{"mcp.yaml", ".mcp.json"} {
		servers, err := readFile(filepath.Join(dir, file))
		if err != nil || servers != nil {
			return servers, file, err
		}
	}

	return nil, "", nil
}

func Load(root string) (Servers, error) { return WithPlugin(root, "", nil) }

// Also used before publishing a staged install/update to catch conflicts.
func WithPlugin(root, name string, staged Servers) (Servers, error) {
	local, err := readFile(filepath.Join(root, "mcp.yaml"))
	if err != nil {
		return nil, err
	}

	result := Servers{}

	merge := func(source string, servers Servers) error {
		for id, s := range servers {
			if _, override := local[id]; override {
				continue
			}

			if old, ok := result[id]; ok {
				return fmt.Errorf("MCP %s defined by %s and %s; override in mcp.yaml", id, old.Source, source)
			}

			s.Source = source
			result[id] = s
		}

		return nil
	}
	if err := merge(name, staged); err != nil {
		return nil, err
	}

	dir := filepath.Join(root, "plugins")

	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || e.Name() == name {
			continue
		}

		servers, _, err := Plugin(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}

		if err := merge(e.Name(), servers); err != nil {
			return nil, err
		}
	}

	for id, s := range local {
		s.Source = "mcp.yaml"
		result[id] = s
	}

	for id, s := range result {
		if s.Disabled {
			delete(result, id)
			continue
		}

		s.authDir = filepath.Join(root, "auth")
		result[id] = s
	}

	return result, nil
}

// StagePlugin checks conflicts before the snapshot is published.
func StagePlugin(root, name, clone, stage string) (bool, error) {
	servers, file, err := Plugin(clone)
	if err != nil {
		return false, err
	}

	if _, err := WithPlugin(root, name, servers); err != nil {
		return false, err
	}

	if file != "" {
		if err := os.Rename(filepath.Join(clone, file), filepath.Join(stage, file)); err != nil {
			return false, err
		}
	}

	return len(servers) > 0, nil
}
