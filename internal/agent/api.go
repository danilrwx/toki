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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/auth"
)

// Model is the flat YAML configuration. The runtime keeps endpoint and
// generation settings separate from the session and tool connections.
type Model struct {
	Responses      bool           `yaml:"-"`
	ChatGPT        bool           `yaml:"-"`
	Provider       string         `yaml:"-"`
	NoAuth         bool           `yaml:"-"`
	CacheWarnAfter *time.Duration `yaml:"cache_warn_after"`
	Efforts        []string       `yaml:"efforts"`
	Prices         *Prices        `yaml:"prices"`
	ContextWindow  int            `yaml:"context_window"`
	Reasoning      string         `yaml:"reasoning_effort"`
	ID             string         `yaml:"id"`
	URL            string         `yaml:"url"`
	KeyEnv         string         `yaml:"key_env"`
}

// Prices are optional USD per million tokens, including the cached input rate.
type Prices struct {
	Input  float64  `yaml:"input"`
	Output float64  `yaml:"output"`
	Cached *float64 `yaml:"cached"`
}

type message struct {
	Images           []string          `json:"images,omitempty"`
	Items            []json.RawMessage `json:"response_items,omitempty"`
	Command          string            `json:"-"`
	cached           *int
	promptTokens     int // Local usage metadata, never sent back to the provider.
	completionTokens int
	measured         bool
	Role             string `json:"role"`
	Content          string `json:"content"`
	Calls            []call `json:"tool_calls,omitempty"`
	CallID           string `json:"tool_call_id,omitempty"`
}

type call struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

const (
	bashFunction = `{"name":"bash","description":"Run Bash in the project. Batch related checks; filter large output.","parameters":{"type":"object","required":["command"],"properties":{"command":{"type":"string"}},"additionalProperties":false}}`
	bashTool     = `{"type":"function","function":` + bashFunction + `}`
)

var client = &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type provider struct {
	URL, Provider, KeyEnv      string
	Responses, ChatGPT, NoAuth bool
}

func (m Model) provider() provider {
	return provider{m.URL, m.Provider, m.KeyEnv, m.Responses, m.ChatGPT, m.NoAuth}
}

type generation struct {
	ID, Reasoning string
	Prices        *Prices
}

func (m Model) generation() generation { return generation{m.ID, m.Reasoning, m.Prices} }

type requestMode uint8

const (
	textOnly requestMode = iota
	withTools
	cacheRefresh
)

func (a *Agent) complete(ctx context.Context, history []message, mode requestMode, extra ...map[string]any) (message, error) {
	m := a.provider

	u, err := url.Parse(m.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "127.0.0.1")) {
		return message{}, errors.New("expected HTTPS endpoint or loopback HTTP")
	}

	base := strings.TrimSuffix(m.URL, "/chat/completions")
	if m.Responses {
		base = strings.TrimSuffix(m.URL, "/responses")
	}

	if m.ChatGPT && (!m.Responses || m.URL != auth.OpenAI+"/responses") {
		return message{}, errors.New("invalid ChatGPT endpoint")
	}

	profile := auth.Profile{Name: m.Provider, Base: base, Env: m.KeyEnv, ChatGPT: m.ChatGPT}

	var key string
	if !m.NoAuth {
		key, err = profile.Token(ctx)
		if err != nil {
			return message{}, err
		}
	}

	if m.NoAuth && u.Hostname() != "127.0.0.1" {
		return message{}, errors.New("no-auth requires loopback")
	}

	if !m.NoAuth && key == "" {
		if m.ChatGPT {
			return message{}, fmt.Errorf("sign in first: /login %s", m.Provider)
		}

		if m.Provider != "" {
			return message{}, fmt.Errorf("missing API key: %s (or use /login %s)", m.KeyEnv, m.Provider)
		}

		return message{}, fmt.Errorf("missing API key: %s", m.KeyEnv)
	}

	var body map[string]any
	// Use the same session identity for prompt caching and HTTP routing.
	retention := a.Retention()

	useAffinity := retention != "" && a.session.cacheKey != ""
	if m.Responses {
		body = a.model.responsesBody(history)
		if retention != "" && retention != "auto" {
			body["prompt_cache_retention"] = retention
		}

		if useAffinity {
			body["prompt_cache_key"] = a.session.cacheKey
		}
	} else {
		body = a.model.chatBody(history)
	}

	if mode != textOnly {
		bash := bashTool
		if m.Responses {
			bash = `{"type":"function",` + bashFunction[1:]
		}

		defs := []any{json.RawMessage(bash)}

		for _, fn := range extra {
			if m.Responses {
				fn["type"] = "function"
				fn["strict"] = false
				defs = append(defs, fn)
			} else {
				defs = append(defs, map[string]any{"type": "function", "function": fn})
			}
		}

		body["tools"] = defs
	}

	if mode == cacheRefresh {
		body["tool_choice"] = "none"
		body["max_output_tokens"] = refreshOutput
	} else {
		a.session.trace(body, history)
	}

	data, err := json.Marshal(body)
	if err != nil {
		return message{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.URL, bytes.NewReader(data))
	if err != nil {
		return message{}, err
	}

	req.Header.Set("Content-Type", "application/json")

	if useAffinity {
		req.Header.Set("Session-Id", a.session.cacheKey)
		req.Header.Set("X-Client-Request-Id", a.session.cacheKey)
	}

	if !m.NoAuth {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	res, err := client.Do(req)
	if err != nil {
		return message{}, err
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode == http.StatusBadRequest && (mode == cacheRefresh || body["prompt_cache_retention"] != nil) {
		// Never print provider bodies: they may echo private request data.
		var failure struct {
			Error struct{ Param, Message string }
		}
		if json.NewDecoder(io.LimitReader(res.Body, 16<<10)).Decode(&failure) == nil {
			for _, field := range []string{"prompt_cache_retention", "max_output_tokens", "tool_choice"} {
				if body[field] == nil || (failure.Error.Param != field && !strings.Contains(failure.Error.Message, field)) {
					continue
				}

				if field == "prompt_cache_retention" {
					return message{}, errors.New("provider HTTP 400 (prompt_cache_retention): set cache.retention to auto")
				}

				return message{}, fmt.Errorf("provider HTTP 400 (%s): set cache.keepalive to false", field)
			}
		}
	}

	if res.StatusCode != http.StatusOK {
		return message{}, fmt.Errorf("provider HTTP %d", res.StatusCode)
	}

	const limit = 8 << 20

	bodyReader := &io.LimitedReader{R: res.Body, N: limit + 1}
	if m.Responses {
		msg, err := parseResponses(bodyReader, mode == withTools)
		if bodyReader.N == 0 {
			return message{}, errors.New("provider response exceeds 8 MiB")
		}

		return msg, err
	}

	raw, err := io.ReadAll(bodyReader)
	if err != nil {
		return message{}, err
	}

	if len(raw) > limit {
		return message{}, errors.New("provider response exceeds 8 MiB")
	}

	return parseChat(raw, mode == withTools)
}

func (reply *message) setUsage(input, output, cached *int) {
	if input != nil && *input >= 0 {
		reply.promptTokens = *input
		if cached != nil && *cached >= 0 && *cached <= *input {
			reply.cached = cached
		}

		if output != nil && *output >= 0 {
			reply.completionTokens = *output
			reply.measured = true
		}
	}
}
