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

// Package config loads local settings, provider catalogs and model preferences.
package config

import (
	"bytes"
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/mcp"
	"github.com/danilrwx/toki/internal/theme"
)

//go:embed config.example.yaml
var exampleConfig string

func Example() string { return exampleConfig }

func Create(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	_, err = f.WriteString(exampleConfig)

	return errors.Join(err, f.Close())
}

func (cfg File) OpenPolicy() agent.OpenPolicy {
	return agent.OpenPolicy{SelectOnOpen: cfg.UI.ResumeLastViewed}
}

func (cfg File) AutonomyMode() string { return cmp.Or(cfg.Autonomy.Mode, "persistent") }

func (cfg File) AgentSettings(alias string) agent.Settings {
	var dir string
	if cfg.Paths.Config != "" {
		dir = filepath.Join(cfg.Paths.Config, "auth")
	}

	cfg.Agents.Efforts = cfg.Models[alias].Efforts
	cfg.Autonomy.Mode = cfg.AutonomyMode()

	return agent.Settings{LoadSkills: cfg.LoadSkills, Agents: cfg.Agents, AuthDir: dir, Transport: cfg.Transport, Servers: cfg.Servers, Bash: cfg.Bash, Cache: cfg.Cache, Context: cfg.ContextPolicy(cfg.Models[alias]), Limits: cfg.Limits, Autonomy: cfg.Autonomy}
}

func (cfg *File) BindSkills(dir string, load agent.SkillLoader) (tool, command bool) {
	cfg.Bash.SkillDir = dir
	cfg.LoadSkills, cfg.Bash.SkillCommand = nil, nil

	if cfg.Skills.Tool && dir != "" {
		cfg.LoadSkills = load
	} else if !cfg.Skills.Tool && (cfg.Skills.Command == nil || *cfg.Skills.Command) {
		cfg.Bash.SkillCommand = load
	}

	return cfg.LoadSkills != nil, cfg.Bash.SkillCommand != nil
}

type UI struct {
	Profile               string           `yaml:"profile"`
	AppearancePreset      string           `yaml:"appearance_preset"`
	Keymap                string           `yaml:"keymap"`
	Appearance            theme.Appearance `yaml:"appearance"`
	Theme                 string           `yaml:"theme"`
	CodeBackground        bool             `yaml:"code_background"`
	TransparentBackground bool             `yaml:"transparent_background"`
	InputBackground       bool             `yaml:"input_background"`
	PromptBackground      bool             `yaml:"prompt_background"`
	ResumeLastViewed      bool             `yaml:"resume_last_viewed"`
	Mouse                 *bool            `yaml:"mouse"`
	ScrollLines           int              `yaml:"scroll_lines"`
	ShowBash              bool             `yaml:"show_bash"`
	Welcome               *bool            `yaml:"welcome"`
	IbisShortcut          *bool            `yaml:"ibis_shortcut"`
	Keybindings           Keybindings      `yaml:"keybindings"`
	QueueCtrlQ            *bool            `yaml:"queue_ctrl_q"`
	QueueCtrlEnter        *bool            `yaml:"queue_ctrl_enter"`
	QueueAltEnter         *bool            `yaml:"queue_alt_enter"`
	BackgroundOnSteer     bool             `yaml:"background_on_steer"`
	BackgroundTasks       *bool            `yaml:"background_tasks"`
	SubscriptionRefresh   *bool            `yaml:"subscription_refresh"`
	Statusline            Statusline       `yaml:"statusline"`
	Notifications         struct {
		Enabled       *bool          `yaml:"enabled,omitempty" json:"enabled,omitempty"`
		After         *time.Duration `yaml:"after,omitempty" json:"after,omitempty"`
		OnlyUnfocused *bool          `yaml:"only_unfocused,omitempty" json:"only_unfocused,omitempty"`
	} `yaml:"notifications"`
}

type File struct {
	LoadSkills agent.SkillLoader `yaml:"-"`
	Agents     agent.Delegation  `yaml:"agents"`
	Skills     struct {
		Discovery string `yaml:"discovery"`
		Tool      bool   `yaml:"tool"`
		Command   *bool  `yaml:"command"`
	} `yaml:"skills"`
	Recap               agent.RecapSettings `yaml:"recap"`
	HTTPProxy           string              `yaml:"http_proxy"`
	HTTPProxyPassToBash *bool               `yaml:"http_proxy_pass_to_bash"`
	Transport           http.RoundTripper   `yaml:"-"`
	NoColor             bool                `yaml:"-"`
	Palette             *theme.Palette      `yaml:"-"`
	Paths               Paths               `yaml:"-"`
	Context             agent.ContextPolicy `yaml:"context"`
	UI                  UI                  `yaml:"ui"`
	profileFields       map[string]bool
	Update              struct {
		Automatic *bool `yaml:"automatic"`
	} `yaml:"update"`
	Version   string                 `yaml:"-"`
	Cache     agent.CachePolicy      `yaml:"cache"`
	Autonomy  agent.Autonomy         `yaml:"autonomy"`
	Limits    agent.TurnLimits       `yaml:"limits"`
	Bash      agent.BashEnv          `yaml:"bash"`
	Servers   mcp.Servers            `yaml:"-"`
	Providers map[string]Provider    `yaml:"providers"`
	Aliases   map[string]string      `yaml:"aliases"`
	Default   string                 `yaml:"default"`
	Effort    map[string]string      `yaml:"effort"`
	Models    map[string]agent.Model `yaml:"models"`
	Path      string                 `yaml:"-"`
}

func (paths Paths) Read(config string) (File, error) {
	cfg, err := paths.Inspect(config)
	if errors.Is(err, os.ErrNotExist) {
		if err := Create(config); err != nil {
			return cfg, err
		}

		return cfg, fmt.Errorf("created %s; check the endpoint, replace YOUR_MODEL_ID and set the API key environment variable before retrying", config)
	}

	return cfg, err
}

func (paths Paths) ThemeDir() string {
	if paths.Themes != "" {
		return paths.Themes
	}

	return filepath.Join(paths.Config, "themes")
}

const MaxScrollLines = 10

func (cfg File) decode(config string, data []byte) (File, error) {
	if err := cfg.initProfile(data); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	cfg.Agents = agent.DefaultDelegation()
	cfg.Recap.Enabled = true
	cfg.UI.BackgroundOnSteer = true
	cfg.UI.ScrollLines = 3
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return cfg, fmt.Errorf("%s: expected one YAML document", config)
	}

	if cfg.UI.ScrollLines < 1 || cfg.UI.ScrollLines > MaxScrollLines {
		return cfg, fmt.Errorf("%s: ui.scroll_lines: expected 1 to %d", config, MaxScrollLines)
	}

	if err := cfg.ValidateKeybindings(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	palette, err := theme.Load(cfg.Paths.ThemeDir(), cfg.UI.Theme)
	if err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if cfg.Skills.Tool && cfg.Skills.Command != nil && *cfg.Skills.Command {
		return cfg, fmt.Errorf("%s: enable only one of skills.tool and skills.command", config)
	}

	switch cfg.Skills.Discovery {
	case "":
		cfg.Skills.Discovery = "compact"
	case "compact", "names", "full":
	default:
		return cfg, fmt.Errorf("%s: skills.discovery: expected compact, names or full", config)
	}

	cfg.Palette = palette
	if err := cfg.Recap.Validate(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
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

	if err := cfg.Autonomy.Validate(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := cfg.Limits.Validate(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := cfg.UI.Appearance.Validate(); err != nil {
		return cfg, err
	}

	if err := cfg.UI.Statusline.normalize(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := cfg.Prepare(); err != nil {
		return cfg, fmt.Errorf("%s: %w", config, err)
	}

	if err := cfg.resolveAgents(); err != nil {
		return cfg, fmt.Errorf("agents: %w", err)
	}

	cfg.loadDefaultModel()

	return cfg, nil
}

func (cfg File) SelectModel(alias string) (agent.Model, string, error) {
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
		return agent.Model{}, "", fmt.Errorf("replace YOUR_MODEL_ID in %s before retrying", cfg.Path)
	}

	if model.ID == "" {
		return agent.Model{}, "", fmt.Errorf("unknown model: %q", alias)
	}

	model.Reasoning = cfg.ModelEffort(alias, model)

	return cfg.priceModel(model), alias, nil
}

func (cfg File) ModelEffort(alias string, model agent.Model) string {
	if effort, ok := cfg.Effort[alias]; ok {
		return effort
	}

	return model.Reasoning
}

func (cfg File) ContextPolicy(model agent.Model) agent.ContextPolicy {
	policy := cfg.Context

	policy.Window = model.ContextWindow
	if policy.Window == 0 {
		policy.Window, _ = ReferenceWindow(model)
	}

	if p := ReferencePrices(model); p != nil && p.Long != nil {
		policy.StandardLimit = p.Above
		if !policy.AllowsExtended() && (policy.Window == 0 || policy.Window > p.Above) {
			policy.Window = p.Above
		}
	}

	return policy
}

func (paths Paths) ConfigPath(config string) string {
	root := paths.Config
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
func (paths Paths) Inspect(config string) (File, error) {
	cfg := File{Path: config, Paths: paths}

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

func (cfg File) BackgroundTasksEnabled() bool {
	return cfg.UI.BackgroundTasks == nil || *cfg.UI.BackgroundTasks
}

func (cfg File) IbisShortcutEnabled() bool {
	return cfg.UI.IbisShortcut == nil || *cfg.UI.IbisShortcut
}

func (cfg File) WelcomeEnabled() bool {
	return os.Getenv("TOKI_WELCOME") != "0" && (cfg.UI.Welcome == nil || *cfg.UI.Welcome)
}

func (cfg File) UpdatesEnabled() bool {
	return os.Getenv("TOKI_AUTO_UPDATE") != "0" && (cfg.Update.Automatic == nil || *cfg.Update.Automatic)
}

func (cfg File) RefreshLimits() bool {
	return cfg.UI.SubscriptionRefresh == nil || *cfg.UI.SubscriptionRefresh
}

type Paths struct{ Home, Project, Config, Cache, Themes string }

func LocalPaths() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, err
	}

	cwd, err := os.Getwd()
	if err != nil {
		return Paths{}, err
	}

	cache, _ := os.UserCacheDir()

	configHome := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(configHome) {
		configHome = filepath.Join(home, ".config")
	}

	return Paths{Home: home, Project: cwd, Config: filepath.Join(home, ".config", "toki"), Cache: cache, Themes: filepath.Join(configHome, "toki", "themes")}, nil
}
