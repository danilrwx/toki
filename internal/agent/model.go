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

package agent

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Model is the flat YAML configuration. The runtime keeps endpoint and
// generation settings separate from the session and tool connections.
type Model struct {
	Anthropic       bool           `yaml:"-"`
	AnthropicBearer bool           `yaml:"-"`
	MaxOutputTokens int            `yaml:"max_output_tokens"`
	Responses       bool           `yaml:"-"`
	ChatGPT         bool           `yaml:"-"`
	Provider        string         `yaml:"-"`
	NoAuth          bool           `yaml:"-"`
	CacheWarnAfter  *time.Duration `yaml:"cache_warn_after"`
	Efforts         []string       `yaml:"efforts"`
	Prices          *Prices        `yaml:"prices"`
	ContextWindow   int            `yaml:"context_window"`
	Reasoning       string         `yaml:"reasoning_effort"`
	ID              string         `yaml:"id"`
	URL             string         `yaml:"url"`
	KeyEnv          string         `yaml:"key_env"`
}

// Prices are optional USD per million tokens, including the cached input rate.
type Prices struct {
	Reference  bool     `yaml:"-" json:"-"`
	Above      int      `yaml:"-" json:"-"`
	Long       *Prices  `yaml:"-" json:"-"`
	Input      float64  `yaml:"input"`
	Output     float64  `yaml:"output"`
	Cached     *float64 `yaml:"cached"`
	CacheWrite *float64 `yaml:"cache_write,omitempty"`
}

type provider struct {
	URL, Provider, KeyEnv                                  string
	Responses, ChatGPT, NoAuth, Anthropic, AnthropicBearer bool
}

func (m Model) provider() provider {
	return provider{m.URL, m.Provider, m.KeyEnv, m.Responses, m.ChatGPT, m.NoAuth, m.Anthropic, m.AnthropicBearer}
}

type generation struct {
	CacheWarnAfter  *time.Duration
	ID, Reasoning   string
	Prices          *Prices
	MaxOutputTokens int
}

func (m Model) generation() generation {
	return generation{m.CacheWarnAfter, m.ID, m.Reasoning, m.Prices, m.MaxOutputTokens}
}

func endpointID(model Model) string {
	scope := model.URL
	if model.Provider != "" {
		protocol := "openai-chat-completions"
		if model.Responses {
			protocol = "openai-responses"
		} else if model.Anthropic {
			protocol = "anthropic-messages"
		}

		if model.ChatGPT {
			protocol += "/chatgpt"
		}

		scope = strings.Join([]string{model.Provider, protocol, model.KeyEnv, model.URL}, "\x00")
	}

	return fmt.Sprintf("%x", sha256.Sum256([]byte(scope)))
}

// Include the authentication mode and exact URL in the approval, even when
// compatibility requires retaining an older on-disk endpoint hash.
func connectionID(m Model) string { return fmt.Sprintf("%x", digest(m.provider())) }

func (a *Agent) ConnectionApproved(m Model) bool {
	return a.SameConnection(m) || slices.Contains(a.session.ApprovedConnections, connectionID(m))
}

func (a *Agent) NeedsConnectionApproval(m Model) bool {
	return !a.ConnectionApproved(m) && (a.session.HasTurns() || a.session.DraftOnly || len(a.pendingSkills) > 0 || len(a.session.Messages) > 0 && a.session.Messages[0].Content != prompt)
}

// SameConnection includes the protocol and credential source, not just the URL.
func (a *Agent) SameConnection(model Model) bool { return model.provider() == a.provider }

// SwitchModel retains history and refuses an unapproved connection.
func (a *Agent) SwitchModel(alias string, model Model) error {
	return a.switchModel(alias, model, false)
}

// ApproveConnection is used only after the user explicitly accepts sharing history.
func (a *Agent) ApproveConnection(alias string, model Model) error {
	return a.switchModel(alias, model, true)
}

func (a *Agent) switchModel(alias string, model Model, approved bool) error {
	changed := !a.SameConnection(model)
	if a.NeedsConnectionApproval(model) && !approved {
		return errors.New("confirm before sending history to another connection")
	}

	s := a.session
	if !changed && s.Alias == alias && s.ModelID == model.ID {
		return nil
	}

	next := s.sessionMeta
	if changed || a.model.ID != model.ID {
		next.PortableReplay = true
		next.Estimated = true
		next.ContextTokens = s.contextSize()
		next.PromptTokens = 0
		next.Cache = CacheSample{}
		next.LastHit = time.Time{}
	}

	next.Effort, next.EffortBase = nil, nil
	next.ModelID = model.ID

	next.Alias = alias
	if s.HasTranscript() {
		next.ModelChanges = append(slices.Clone(s.ModelChanges), ModelChange{After: len(s.Messages), Alias: alias, Order: s.eventOrder()})
	}

	if changed {
		next.AffinityRoot = ""
		next.Endpoint = endpointID(model)
		next.Binding = connectionID(model)
		next.DraftApproval = ""

		if approved || a.ConnectionApproved(model) {
			_, data, err := s.readDraft()
			if err != nil {
				return err
			}

			next.DraftApproval = draftApproval(next.Binding, data)
		}

		next.ApprovedConnections = slices.Clone(s.ApprovedConnections)

		if a.provider.URL != "" {
			old := connectionID(a.config())
			if !slices.Contains(next.ApprovedConnections, old) {
				next.ApprovedConnections = append(next.ApprovedConnections, old)
			}
		}

		id := connectionID(model)
		if !slices.Contains(next.ApprovedConnections, id) {
			next.ApprovedConnections = append(next.ApprovedConnections, id)
		}
	}
	// An existing session must remember the choice even if the user exits
	// before sending another prompt. Never publish an empty chat or edit draft.
	if err := s.changePreference(next); err != nil {
		return fmt.Errorf("save model selection: %w", err)
	}

	if changed {
		s.cacheKey = fmt.Sprintf("%x", sha256.Sum256([]byte(s.Endpoint+"/"+s.ID())))
	}

	a.retry = nil
	a.idle = idleBudget{}

	a.model = model.generation()
	a.defaultEffort = model.Reasoning

	if changed {
		a.provider = model.provider()
		h := newHTTPModel(a.provider, s.paths.home)
		h.configure(a.transport, a.authDir)
		a.backend = h
		a.ClearLimits()
	}

	return nil
}

func (a *Agent) SetEffort(effort string) error {
	return a.setEffort(&effort, a.defaultEffort)
}

// SetDefaultEffort applies the configured effort and removes the chat override.
func (a *Agent) SetDefaultEffort(effort string) error {
	return a.setEffort(nil, effort)
}

func (a *Agent) setEffort(override *string, base string) error {
	next := a.session.sessionMeta
	next.Effort, next.EffortBase = override, nil
	effort := base

	if override != nil {
		next.EffortBase = &base
		effort = *override
	}

	if err := a.session.changePreference(next); err != nil {
		return fmt.Errorf("save reasoning effort: %w", err)
	}

	a.idle = idleBudget{}
	a.model.Reasoning = effort
	a.defaultEffort = base

	return nil
}

// ReloadModel updates generation settings only. Changing a connection or
// model requires the explicit selection and approval path.
func (a *Agent) ReloadModel(model Model) error {
	if model.ID != a.model.ID || !a.SameConnection(model) {
		return RequestIssue{Kind: ModelChanged, Detail: "active model or connection changed"}
	}

	// Match resume: a new configured baseline supersedes a chat override.
	if model.Reasoning != a.defaultEffort && a.session.Effort != nil {
		if err := a.SetDefaultEffort(model.Reasoning); err != nil {
			return err
		}
	}

	a.model = model.generation()

	a.defaultEffort = model.Reasoning
	if override := a.session.Effort; override != nil {
		a.model.Reasoning = *override
	}

	a.idle = idleBudget{}

	return nil
}

func (a *Agent) config() Model {
	p := a.provider
	return Model{CacheWarnAfter: a.model.CacheWarnAfter, URL: p.URL, KeyEnv: p.KeyEnv, Provider: p.Provider, NoAuth: p.NoAuth, ChatGPT: p.ChatGPT, Responses: p.Responses, Anthropic: p.Anthropic, AnthropicBearer: p.AnthropicBearer, MaxOutputTokens: a.model.MaxOutputTokens, ID: a.model.ID, Reasoning: a.model.Reasoning, Prices: a.model.Prices}
}
