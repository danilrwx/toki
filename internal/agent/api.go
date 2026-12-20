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
	"path/filepath"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/auth"
	"github.com/danilrwx/toki/internal/mcp"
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

type message struct {
	ReplayOrigin string            `json:"replay_origin,omitempty"`
	Reply        *ReplyStats       `json:"local_reply_stats,omitempty"`
	MCPOK        bool              `json:"mcp_ok,omitempty"`
	BashOK       bool              `json:"bash_ok,omitempty"`
	Images       []string          `json:"images,omitempty"`
	Items        []json.RawMessage `json:"response_items,omitempty"`
	Command      string            `json:"-"`
	Role         string            `json:"role"`
	Content      string            `json:"content"`
	Calls        []call            `json:"tool_calls,omitempty"`
	CallID       string            `json:"tool_call_id,omitempty"`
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

// A rejected completion may still carry billable counters, never executable calls.
type completion struct {
	cacheWrite int
	refresh    bool
	message
	cached           *int
	promptTokens     int // Local usage metadata, never sent back to the provider.
	completionTokens int
	measured         bool

	limits Limits
	prefix prefixState
	report PrefixReport
}

func (r completion) reported() bool {
	return r.measured || r.promptTokens > 0 || r.completionTokens > 0 || r.cached != nil
}

type modelRequest struct {
	model               generation
	history             []message
	mode                requestMode
	tools               []mcp.Definition
	retention, cacheKey string
	prefix              prefixState
}

type completer interface {
	Complete(context.Context, modelRequest) (completion, error)
}
type tokenSource interface {
	Token(context.Context) (string, error)
}

type httpModel struct {
	provider provider
	client   *http.Client
	auth     tokenSource
}

func newHTTPModel(m provider, home string) *httpModel {
	var authDir string
	if home != "" {
		authDir = filepath.Join(home, ".config", "toki", "auth")
	}

	base := strings.TrimSuffix(m.URL, "/chat/completions")
	if m.Responses {
		base = strings.TrimSuffix(m.URL, "/responses")
	} else if m.Anthropic {
		base = strings.TrimSuffix(m.URL, "/messages")
	}

	return &httpModel{
		provider: m,
		client:   &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		auth:     auth.Profile{Dir: authDir, Name: m.Provider, Base: base, Env: m.KeyEnv, ChatGPT: m.ChatGPT},
	}
}

type provider struct {
	URL, Provider, KeyEnv                                  string
	Responses, ChatGPT, NoAuth, Anthropic, AnthropicBearer bool
}

func (m Model) provider() provider {
	return provider{m.URL, m.Provider, m.KeyEnv, m.Responses, m.ChatGPT, m.NoAuth, m.Anthropic, m.AnthropicBearer}
}

type generation struct {
	ID, Reasoning   string
	Prices          *Prices
	MaxOutputTokens int
}

func (m Model) generation() generation {
	return generation{m.ID, m.Reasoning, m.Prices, m.MaxOutputTokens}
}

type requestMode uint8

const (
	textOnly requestMode = iota
	withTools
	cacheRefresh
)

func (a *Agent) complete(ctx context.Context, history []message, mode requestMode, defs []mcp.Definition) (completion, error) {
	if a.contextPolicy.StandardLimit > 0 && !a.contextPolicy.AllowsExtended() {
		used, _ := a.ContextSize()
		if len(history) > len(a.session.Messages) {
			used += estimateTokens(history[len(a.session.Messages):])
		}

		if a.contextPolicy.exceedsStandard(max(used, estimateTokens(history))) {
			return completion{}, diagnosticError{fmt.Errorf("extended context disabled · near %d input tokens · try /compact or /new", a.contextPolicy.StandardLimit)}
		}
	}

	req := modelRequest{model: a.model, history: a.portableHistory(history), mode: mode, tools: defs, retention: a.Retention(), cacheKey: a.session.cacheKey, prefix: a.prefix}

	reply, err := a.backend.Complete(ctx, req)

	reply.refresh = mode == cacheRefresh
	if reply.report.Known && (reply.reported() || err == nil) {
		a.usageMu.Lock()
		a.prefix = reply.prefix
		a.report = reply.report
		a.usageMu.Unlock()
	}

	if a.provider.ChatGPT {
		a.mergeLimits(reply.limits)
	}

	return reply, err
}

func (h *httpModel) token(ctx context.Context) (string, error) {
	m := h.provider

	u, err := url.Parse(m.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "127.0.0.1")) {
		return "", errors.New("expected HTTPS endpoint or loopback HTTP")
	}

	if m.ChatGPT && (m.Anthropic || !m.Responses || m.URL != auth.OpenAI+"/responses") {
		return "", errors.New("invalid ChatGPT endpoint")
	}

	var key string
	if !m.NoAuth {
		key, err = h.auth.Token(ctx)
		if err != nil {
			return "", err
		}
	}

	if m.NoAuth && u.Hostname() != "127.0.0.1" {
		return "", errors.New("no-auth requires loopback")
	}

	if !m.NoAuth && key == "" {
		if m.ChatGPT {
			return "", fmt.Errorf("sign in first: /login %s", m.Provider)
		}

		if m.Provider != "" {
			return "", fmt.Errorf("missing API key: %s (or use /login %s)", m.KeyEnv, m.Provider)
		}

		return "", fmt.Errorf("missing API key: %s", m.KeyEnv)
	}

	return key, nil
}

func (input modelRequest) body(m provider) map[string]any {
	if m.Anthropic {
		return input.anthropicBody()
	}

	history, mode := input.history, input.mode

	var body map[string]any
	// Use the same session identity for prompt caching and HTTP routing.
	retention := input.retention

	useAffinity := retention != "" && input.cacheKey != ""
	if m.Responses {
		body = input.model.responsesBody(history)
		if retention != "" && retention != "auto" {
			body["prompt_cache_retention"] = retention
		}

		if useAffinity {
			body["prompt_cache_key"] = input.cacheKey
		}
	} else {
		body = input.model.chatBody(history)
	}

	if mode != textOnly {
		bash := bashTool
		if m.Responses {
			bash = `{"type":"function",` + bashFunction[1:]
		}

		defs := []any{json.RawMessage(bash)}

		for _, tool := range input.tools {
			fn := map[string]any{"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters}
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
	}

	return body
}

func (h *httpModel) Complete(ctx context.Context, input modelRequest) (out completion, err error) {
	m := h.provider
	mode := input.mode
	history := input.history

	key, err := h.token(ctx)
	if err != nil {
		return completion{}, err
	}

	body := input.body(m)

	prefix, report := trace(input.prefix, body, history)
	defer func() { out.prefix = prefix; out.report = report }()

	data, err := json.Marshal(body)
	if err != nil {
		return completion{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.URL, bytes.NewReader(data))
	if err != nil {
		return completion{}, err
	}

	req.Header.Set("Content-Type", "application/json")

	if input.retention != "" && input.cacheKey != "" {
		req.Header.Set("Session-Id", input.cacheKey)
		req.Header.Set("X-Client-Request-Id", input.cacheKey)
	}

	if m.Anthropic {
		req.Header.Set("Anthropic-Version", AnthropicVersion)
	}

	if !m.NoAuth {
		if m.Anthropic && !m.AnthropicBearer {
			req.Header.Set("X-API-Key", key)
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}

	res, err := h.client.Do(req)
	if err != nil {
		return completion{}, err
	}
	defer func() { _ = res.Body.Close() }()

	var limits Limits
	if m.ChatGPT {
		limits.limitHeaders(res.Header)
		defer func() { out.limits = limits }()
	}

	if res.StatusCode != http.StatusOK {
		return rejectedHTTP(res, body, m.Anthropic)
	}

	return decodeHTTP(res.Body, m, mode == withTools, &limits)
}

func rejectedHTTP(res *http.Response, body map[string]any, anthropic bool) (completion, error) {
	result, err := httpFailure(res, body, anthropic)
	return result, diagnosticError{err}
}

func httpFailure(res *http.Response, body map[string]any, anthropic bool) (completion, error) {
	// Read only a bounded error envelope. Never return the body or execute calls.
	var (
		failure struct {
			Error providerFailure
			Usage struct {
				Input      *int `json:"input_tokens"`
				Output     *int `json:"output_tokens"`
				Prompt     *int `json:"prompt_tokens"`
				Completion *int `json:"completion_tokens"`
				Chat       struct {
					Cached *int `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
				Responses struct {
					Cached *int `json:"cached_tokens"`
				} `json:"input_tokens_details"`
			}
		}
		result completion
	)

	if json.NewDecoder(io.LimitReader(res.Body, 16<<10)).Decode(&failure) == nil {
		u := failure.Usage
		if u.Input != nil || u.Output != nil {
			result.setUsage(u.Input, u.Output, u.Responses.Cached)
		} else {
			result.setUsage(u.Prompt, u.Completion, u.Chat.Cached)
		}

		if res.StatusCode == http.StatusBadRequest {
			for _, field := range []string{"prompt_cache_retention", "max_output_tokens", "tool_choice"} {
				if body[field] == nil || (failure.Error.Param != field && !strings.Contains(failure.Error.Message, field)) {
					continue
				}

				if field == "prompt_cache_retention" {
					return result, errors.New("provider HTTP 400 (prompt_cache_retention): set cache.retention to auto")
				}

				return result, fmt.Errorf("provider HTTP 400 (%s): set cache.keepalive to false", field)
			}
		}

		if anthropic && res.StatusCode == 400 && failure.Error.Type == "invalid_request_error" && anthropicContextError(failure.Error.Message) {
			return result, fmt.Errorf("provider HTTP 400 · %w", errContextFull)
		}

		if err := failure.Error.diagnostic(); err != nil {
			if errors.Is(err, errContextFull) && res.StatusCode != 400 && res.StatusCode != 413 && res.StatusCode != 422 {
				return result, fmt.Errorf("provider HTTP %d", res.StatusCode)
			}

			return result, fmt.Errorf("provider HTTP %d · %w", res.StatusCode, err)
		}
	}

	return result, fmt.Errorf("provider HTTP %d", res.StatusCode)
}

func decodeHTTP(body io.Reader, p provider, allowTools bool, limits *Limits) (completion, error) {
	const limit = 8 << 20

	bodyReader := &io.LimitedReader{R: body, N: limit + 1}
	if p.Responses {
		msg, err := limits.parseResponses(bodyReader, allowTools)
		if bodyReader.N == 0 {
			return completion{}, errors.New("provider response exceeds 8 MiB")
		}

		return msg, err
	}

	raw, err := io.ReadAll(bodyReader)
	if err != nil {
		return completion{}, err
	}

	if len(raw) > limit {
		return completion{}, errors.New("provider response exceeds 8 MiB")
	}

	if p.Anthropic {
		return parseAnthropic(raw, allowTools)
	}

	return parseChat(raw, allowTools)
}

func (reply *completion) setUsage(input, output, cached *int) {
	if input != nil && *input >= 0 {
		reply.promptTokens = *input
		if cached != nil && *cached >= 0 && *cached <= *input {
			reply.cached = cached
		}
	}

	if output != nil && *output >= 0 {
		reply.completionTokens = *output
		reply.measured = input != nil && *input >= 0
	}
}
