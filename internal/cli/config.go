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
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"go.yaml.in/yaml/v3"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/skills"
)

//go:embed config.example.yaml
var exampleConfig []byte

func createConfig(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	_, err = f.Write(exampleConfig)

	return errors.Join(err, f.Close())
}

func (cfg configFile) configureAgent(a *agent.Agent) {
	a.SetServers(cfg.servers)
	a.SetBashEnv(cfg.Bash)
	a.SetCachePolicy(cfg.Cache)
	cfg.configureContext(a)
}

type configFile struct {
	noColor bool
	paths   appPaths
	Context agent.ContextPolicy `yaml:"context"`
	UI      struct {
		Mouse               *bool `yaml:"mouse"`
		ShowBash            bool  `yaml:"show_bash"`
		Welcome             *bool `yaml:"welcome"`
		SubscriptionRefresh *bool `yaml:"subscription_refresh"`
	} `yaml:"ui"`
	Update struct {
		Automatic *bool `yaml:"automatic"`
	} `yaml:"update"`
	version   string
	Cache     agent.CachePolicy `yaml:"cache"`
	Bash      agent.BashEnv     `yaml:"bash"`
	servers   mcp.Servers
	Providers map[string]provider    `yaml:"providers"`
	Aliases   map[string]string      `yaml:"aliases"`
	Default   string                 `yaml:"default"`
	Effort    map[string]string      `yaml:"effort"`
	Models    map[string]agent.Model `yaml:"models"`
	path      string
}

func (paths appPaths) readConfig(config string) (configFile, error) {
	cfg, err := paths.inspect(config)
	if errors.Is(err, os.ErrNotExist) {
		if err := createConfig(config); err != nil {
			return cfg, err
		}

		return cfg, fmt.Errorf("created %s; check the endpoint, replace YOUR_MODEL_ID and set the API key environment variable before retrying", config)
	}

	return cfg, err
}

func (cfg configFile) decode(config string, data []byte) (configFile, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return cfg, fmt.Errorf("%s: expected one YAML document", config)
	}

	if err := cfg.Context.Validate(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := cfg.Cache.Validate(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := cfg.Bash.Validate(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := cfg.prepare(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	cfg.loadDefaultModel()

	return cfg, nil
}

func (cfg configFile) selectModel(alias string) (agent.Model, string, error) {
	if alias == "" {
		alias = cfg.Default
	}

	model, ok := cfg.Models[alias]
	if !ok && strings.Contains(alias, "/") {
		var err error

		model, err = cfg.resolve(alias)
		if err != nil {
			return agent.Model{}, "", err
		}

		cfg.Models[alias] = model
	}

	if model.ID == "YOUR_MODEL_ID" {
		return agent.Model{}, "", fmt.Errorf("replace YOUR_MODEL_ID in %s before retrying", cfg.path)
	}

	if model.ID == "" {
		return agent.Model{}, "", fmt.Errorf("unknown model: %q", alias)
	}

	model.Reasoning = cfg.modelEffort(alias, model)

	return cfg.priceModel(model), alias, nil
}

func (cfg configFile) modelEffort(alias string, model agent.Model) string {
	if effort, ok := cfg.Effort[alias]; ok {
		return effort
	}

	return model.Reasoning
}

func (cfg configFile) configureContext(a *agent.Agent) {
	model := cfg.Models[a.Session().Alias]
	policy := cfg.contextPolicy(model)
	a.SetContextPolicy(policy)
}

func (cfg configFile) contextPolicy(model agent.Model) agent.ContextPolicy {
	policy := cfg.Context

	policy.Window = model.ContextWindow
	if policy.Window == 0 {
		policy.Window, _ = referenceWindow(model)
	}

	if p := referencePrices(model); p != nil && p.Long != nil {
		policy.StandardLimit = p.Above
		if !policy.AllowsExtended() && (policy.Window == 0 || policy.Window > p.Above) {
			policy.Window = p.Above
		}
	}

	return policy
}

func (paths appPaths) configPath(config string) string {
	root := paths.config
	if config == "" {
		config = filepath.Join(root, "config.yaml")
		if _, err := os.Stat(config); errors.Is(err, os.ErrNotExist) {
			legacy := filepath.Join(root, "config.json")
			if _, err := os.Stat(legacy); err == nil {
				config = legacy
			}
		}
	}

	return config
}

const configLimit = 4 << 20

// Inspection must not write a default config or contact any service.
func (paths appPaths) inspect(config string) (configFile, error) {
	cfg := configFile{path: config, paths: paths}

	info, err := os.Stat(config)
	if err != nil {
		return cfg, err
	}

	if !info.Mode().IsRegular() {
		return cfg, errors.New("configuration must be a regular file")
	}

	f, err := os.Open(config)
	if err != nil {
		return cfg, err
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, configLimit+1))
	if err != nil {
		return cfg, err
	}

	if len(data) > configLimit {
		return cfg, errors.New("configuration exceeds 4 MiB")
	}

	return cfg.decode(config, data)
}

func (c *chat) reload() tea.Cmd {
	paths := c.cfg.paths

	cfg, err := paths.inspect(c.cfg.path)
	if err != nil {
		c.add("! Invalid config · run tk doctor")
		return nil
	}

	cfg.version, cfg.noColor = c.cfg.version, c.cfg.noColor
	cfg.loadCatalogs()

	cfg.servers, err = mcp.Load(paths.config)
	if err != nil {
		c.add("! Cannot load MCP configuration")
		return nil
	}

	workspace := skills.Discover(filepath.Join(paths.config, "skills"), paths.home, paths.project)

	instructions, err := workspace.Startup(c.startupSkills)
	if err != nil {
		c.add("! Cannot load project instructions or skills")
		return nil
	}

	if alias := c.agent.Session().Alias; alias != "" {
		model, _, err := cfg.selectModel(alias)
		if err != nil {
			c.add("! Active model missing · choose another model before reloading")
			return nil
		}

		if err := c.agent.ReloadModel(model); err != nil {
			c.add("! " + err.Error())
			return nil
		}
	}

	c.stopLimits()
	c.cfg, c.workspace = cfg, workspace
	cfg.configureAgent(c.agent)
	c.agent.AddSkill(instructions)
	c.expanded = cfg.UI.ShowBash
	c.view.MouseWheelEnabled = cfg.UI.Mouse == nil || *cfg.UI.Mouse
	c.add(fmt.Sprintf("Reloaded config and skills · %d MCP servers", len(cfg.servers)))

	if c.view.MouseWheelEnabled {
		return tea.EnableMouseCellMotion
	}

	return tea.DisableMouse
}
