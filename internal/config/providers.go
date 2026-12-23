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

package config

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/danilrwx/toki/internal/agent"
	"github.com/danilrwx/toki/internal/auth"
)

const (
	responsesAPI = "openai-responses"
	chatAPI      = "openai-chat-completions"
	anthropicAPI = "anthropic-messages"
)

type Provider struct {
	authDir, cacheDir string
	transport         http.RoundTripper
	Starters          []string               `yaml:"-"`
	API               string                 `yaml:"api"`
	BaseURL           string                 `yaml:"base_url"`
	KeyEnv            string                 `yaml:"key_env"`
	Auth              string                 `yaml:"auth"`
	Discovery         bool                   `yaml:"discovery"`
	Models            map[string]agent.Model `yaml:"models"`
}

var (
	providerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	envName      = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
)

func validModelID(id string) bool {
	return id != "" && len(id) <= 512 && !strings.HasPrefix(id, "/") && strings.IndexFunc(id, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }) < 0
}

func (p *Provider) validate() error {
	if p.subscription() {
		p.Starters = strings.Fields(openAIModels)
		if p.BaseURL == "" {
			p.BaseURL = p.subscriptionBase()
		}

		if p.API == "" {
			p.API = responsesAPI
		}
	}

	if p.API == "" {
		p.API = chatAPI
	}

	if p.API != chatAPI && p.API != responsesAPI && p.API != anthropicAPI {
		return fmt.Errorf("unsupported api: %q", p.API)
	}

	p.BaseURL = strings.TrimRight(p.BaseURL, "/")

	u, err := url.Parse(p.BaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(p.BaseURL, "?#") || (u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "127.0.0.1")) {
		return fmt.Errorf("expected HTTPS base_url or HTTP on 127.0.0.1, without credentials, query or fragment")
	}

	if p.Auth == "" {
		if p.API == anthropicAPI {
			p.Auth = "x-api-key"
		} else {
			p.Auth = "bearer"
		}
	}

	if p.BaseURL == auth.Codex && p.Auth != "codex" {
		return fmt.Errorf("OpenAI Codex requires auth: codex")
	}

	switch p.Auth {
	case "chatgpt", "codex":
		if p.BaseURL != p.subscriptionBase() || p.API != responsesAPI || p.KeyEnv != "" || p.Discovery {
			return fmt.Errorf("%s requires its OpenAI Responses endpoint without key_env or discovery", p.Auth)
		}
	case "none":
		if p.KeyEnv != "" || u.Hostname() != "127.0.0.1" {
			return fmt.Errorf("auth: none requires 127.0.0.1 and no key_env")
		}
	case "x-api-key":
		if p.API != anthropicAPI || !envName.MatchString(p.KeyEnv) {
			return fmt.Errorf("x-api-key requires anthropic-messages and key_env")
		}
	case "bearer":
		if !envName.MatchString(p.KeyEnv) {
			return fmt.Errorf("expected key_env for bearer authentication")
		}
	default:
		return fmt.Errorf("unsupported auth: %q", p.Auth)
	}

	for id, m := range p.Models {
		if m.MaxOutputTokens < 0 {
			return fmt.Errorf("negative max_output_tokens for %q", id)
		}

		if m.ContextWindow < 0 {
			return fmt.Errorf("negative context_window for %q", id)
		}

		if !validModelID(id) || m.URL != "" || m.KeyEnv != "" || m.ID != "" {
			return fmt.Errorf("invalid model metadata for %q: use a model ID as the key and set connection fields on the provider", id)
		}
	}

	return nil
}

func (cfg File) resolve(ref string) (agent.Model, error) {
	name, id, _ := strings.Cut(ref, "/")

	p, ok := cfg.Providers[name]
	if !ok || !validModelID(id) {
		return agent.Model{}, fmt.Errorf("unknown model: %q (expected alias or provider/model)", ref)
	}

	return p.model(name, id), nil
}

func (p Provider) model(name, id string) agent.Model {
	m := p.Models[id]
	m.ID = id
	m.Provider = name

	m.URL = p.BaseURL + "/chat/completions"
	switch p.API {
	case responsesAPI:
		m.Responses = true
		m.URL = p.BaseURL + "/responses"
	case anthropicAPI:
		m.Anthropic = true
		m.AnthropicBearer = p.Auth == "bearer"
		m.URL = p.BaseURL + "/messages"
	}

	m.ChatGPT = p.subscription()
	m.KeyEnv = p.KeyEnv
	m.NoAuth = p.Auth == "none"

	return m
}

func (cfg *File) Prepare() error {
	tr, err := proxyTransport(cfg.HTTPProxy)
	if err != nil {
		return err
	}

	cfg.Transport = tr

	if cfg.Bash.Inherit == "" {
		cfg.Bash.Inherit = "all"
	}

	cfg.Bash.HTTPProxy = ""
	if cfg.HTTPProxyPassToBash == nil || *cfg.HTTPProxyPassToBash {
		cfg.Bash.HTTPProxy = cfg.HTTPProxy
	}

	if cfg.Models == nil {
		cfg.Models = make(map[string]agent.Model)
	}

	legacy := map[string]bool{}

	for alias, model := range cfg.Models {
		if model.ContextWindow < 0 {
			return fmt.Errorf("negative context_window for %q", alias)
		}

		name, _, slash := strings.Cut(alias, "/")
		if slash {
			legacy[name] = true
		}

		if _, ok := cfg.Providers[name]; ok && slash {
			return fmt.Errorf("legacy model conflicts with provider: %q", alias)
		}
	}

	if cfg.Providers == nil {
		cfg.Providers = make(map[string]Provider)
	}

	for name, p := range builtins {
		if _, configured := cfg.Providers[name]; !configured && !legacy[name] {
			cfg.Providers[name] = p
		}
	}

	for name, p := range cfg.Providers {
		if !providerName.MatchString(name) {
			return fmt.Errorf("invalid provider ID: %q", name)
		}

		if err := p.validate(); err != nil {
			return fmt.Errorf("provider %s: %w", name, err)
		}

		p.transport = tr
		if cfg.Paths.Config != "" {
			p.authDir = filepath.Join(cfg.Paths.Config, "auth")
			p.cacheDir = cfg.Paths.Cache
		}

		cfg.Providers[name] = p
		for id := range p.Models {
			ref := name + "/" + id
			cfg.Models[ref] = p.model(name, id)
		}
	}

	for alias, ref := range cfg.Aliases {
		if _, ok := cfg.Models[alias]; ok || !providerName.MatchString(alias) {
			return fmt.Errorf("invalid or duplicate alias: %q", alias)
		}

		model, err := cfg.resolve(ref)
		if err != nil {
			return fmt.Errorf("alias %s: %w", alias, err)
		}

		cfg.Models[alias] = model
	}

	// Reserve credential names even for inactive providers and explicit allowlists.
	keys := make(map[string]bool)

	for _, p := range cfg.Providers {
		if p.KeyEnv != "" {
			keys[p.KeyEnv] = true
		}
	}

	for _, m := range cfg.Models {
		if m.KeyEnv != "" {
			keys[m.KeyEnv] = true
		}
	}

	cfg.Bash.ModelKeys = keys

	return nil
}

func (p Provider) Profile(name string) auth.Profile {
	return auth.Profile{Dir: p.authDir, Transport: p.transport, Name: name, Base: p.BaseURL, Env: p.KeyEnv, ChatGPT: p.subscription()}
}

func (p Provider) subscription() bool { return p.Auth == "chatgpt" || p.Auth == "codex" }

func (p Provider) subscriptionBase() string {
	if p.Auth == "codex" {
		return auth.Codex
	}

	return auth.OpenAI
}
