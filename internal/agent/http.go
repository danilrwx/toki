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
	"slices"
	"strings"
	"time"

	"github.com/danilrwx/toki/internal/auth"
	"github.com/danilrwx/toki/internal/diag"
)

const (
	bashFunction = `{"name":"bash","description":"Run Bash in the project. Batch related checks; filter large output.","parameters":{"type":"object","required":["command"],"properties":{"command":{"type":"string"}},"additionalProperties":false}}`
	bashTool     = `{"type":"function","function":` + bashFunction + `}`
)

type tokenSource interface {
	Token(context.Context) (string, error)
}

type rejectedTokenRefresher interface {
	RefreshRejected(context.Context, string) (string, error)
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
		client:   &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		auth:     auth.Profile{Dir: authDir, Name: m.Provider, Base: base, Env: m.KeyEnv, ChatGPT: m.ChatGPT},
	}
}

func (h *httpModel) configure(tr http.RoundTripper, authDir string) {
	h.client.Transport = tr
	if p, ok := h.auth.(auth.Profile); ok {
		p.Transport = tr
		if authDir != "" {
			p.Dir = authDir
		}

		h.auth = p
	}
}

func (m provider) codex() bool { return m.ChatGPT && m.URL == auth.Codex+"/responses" }

func (h *httpModel) token(ctx context.Context) (string, error) {
	m := h.provider

	u, err := url.Parse(m.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "127.0.0.1")) {
		return "", errors.New("expected HTTPS endpoint or loopback HTTP")
	}

	if m.ChatGPT && (m.Anthropic || !m.Responses || (m.URL != auth.OpenAI+"/responses" && !m.codex())) {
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
			return "", RequestIssue{Kind: LoginRequired, Detail: "sign in first", Provider: m.Provider}
		}

		if m.Provider != "" {
			return "", RequestIssue{Kind: LoginRequired, Detail: "missing API key: " + m.KeyEnv, Provider: m.Provider}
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

	retention := input.retention

	useAffinity := retention != "" && input.cacheKey != ""

	if m.Responses {
		if m.codex() {
			history = slices.Clone(history)
			for i := range history {
				if history[i].Role == "system" {
					history[i].Role = "developer"
				}
			}
		}

		body = input.model.responsesBody(history)
		if m.codex() {
			body["parallel_tool_calls"] = true
			if input.promptKey != "" {
				body["prompt_cache_key"] = input.promptKey
			}
		}

		if retention != "" && retention != "auto" {
			body["prompt_cache_retention"] = retention
		}

		if useAffinity {
			body["prompt_cache_key"] = input.promptKey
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

	if input.recapLimit > 0 && !m.codex() {
		id := filepath.Base(input.model.ID)
		switch {
		case m.Responses:
			body["max_output_tokens"] = input.recapLimit
		case strings.HasPrefix(id, "gpt-6"), strings.HasPrefix(id, "gpt-5"):
			body["max_completion_tokens"] = input.recapLimit
		default:
			body["max_tokens"] = input.recapLimit
		}
	}

	if mode == cacheRefresh {
		body["tool_choice"] = "none"
		body["max_output_tokens"] = refreshOutput
	}

	return body
}

func (h *httpModel) Complete(ctx context.Context, input modelRequest) (out completion, err error) {
	m := h.provider
	history := input.history

	key, err := h.token(ctx)
	if err != nil {
		return completion{}, err
	}

	body := input.body(m)
	if input.preview != nil && !m.Responses {
		body["stream"] = true
		if !m.Anthropic {
			body["stream_options"] = map[string]bool{"include_usage": true}
		}
	}

	data, err := json.Marshal(body)
	if err != nil {
		return completion{}, err
	}

	prefix, report := trace(input.prefix, body, history, data)
	defer func() {
		out.prefix, out.report = prefix, report
		for i := range out.prior {
			out.prior[i].prefix, out.prior[i].report = prefix, report
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.URL, bytes.NewReader(data))
	if err != nil {
		return completion{}, err
	}

	req.Header.Set("Content-Type", "application/json")

	if (m.codex() || input.retention != "") && input.cacheKey != "" {
		req.Header.Set("Session-Id", input.cacheKey)
		req.Header.Set("X-Client-Request-Id", input.cacheKey)
	}

	if m.Anthropic {
		req.Header.Set("Anthropic-Version", AnthropicVersion)
	}

	if m.codex() {
		account, err := auth.CodexAccountID(key)
		if err != nil {
			return completion{}, RequestIssue{Kind: LoginRequired, Detail: "invalid OpenAI Codex credential", Provider: m.Provider}
		}

		req.Header.Set("ChatGPT-Account-Id", account)
		req.Header.Set("Originator", "toki")
		req.Header.Set("OpenAI-Beta", "responses=experimental")
		req.Header.Set("Accept", "text/event-stream")
	}

	if !m.NoAuth {
		if m.Anthropic && !m.AnthropicBearer {
			req.Header.Set("X-API-Key", key)
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}

	return h.send(req, input, body)
}

func (h *httpModel) send(req *http.Request, input modelRequest, body map[string]any) (out completion, err error) {
	mode, m := input.mode, h.provider

	var prior []completion

	refreshed := false

	defer func() { out.prior = prior }()

	for attempt := 0; ; attempt++ {
		res, err := h.client.Do(req)
		if err != nil {
			if req.Context().Err() != nil {
				return completion{}, req.Context().Err()
			}

			if mode == cacheRefresh || attempt >= 2 || !retryTransportError(err) {
				return completion{}, err
			}

			if input.onDiag != nil {
				input.onDiag(diag.Event{Code: diag.RequestRetry, Turn: input.diagTurn, Request: input.diagRequest, Mode: input.diagMode, Outcome: diag.Retried, Reason: diag.TransportReason, Attempt: attempt + 2})
			}

			req, err = waitRetry(req, input, 0, attempt, time.Second<<attempt)
			if err != nil {
				return completion{}, err
			}

			continue
		}

		var limits Limits
		if m.ChatGPT {
			limits.limitHeaders(res.Header)
		}

		if res.StatusCode != http.StatusOK {
			out, err = rejectedHTTP(res, body, m.Anthropic)
			_ = res.Body.Close()

			if m.ChatGPT {
				out.limits = limits
			}

			// Codex can send a bare 401; direct access uses an explicit expiry code.
			var issue RequestIssue
			if m.ChatGPT && mode != cacheRefresh && res.StatusCode == http.StatusUnauthorized && !refreshed && !out.reported() && !out.permanent && (m.codex() || errors.As(err, &issue) && issue.Kind == LoginRequired && issue.Detail == "token_expired") {
				if source, ok := h.auth.(rejectedTokenRefresher); ok {
					refreshed = true

					key, refreshErr := source.RefreshRejected(req.Context(), strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
					if refreshErr != nil {
						return out, refreshErr
					}

					if m.codex() {
						account, err := auth.CodexAccountID(key)
						if err != nil || account != req.Header.Get("ChatGPT-Account-Id") {
							return out, RequestIssue{Kind: LoginRequired, Detail: "OpenAI Codex account changed; retry explicitly", Provider: m.Provider}
						}
					}

					next := req.Clone(req.Context())

					next.Body, refreshErr = req.GetBody()
					if refreshErr != nil {
						return out, refreshErr
					}

					next.Header.Set("Authorization", "Bearer "+key)
					req = next

					continue
				}
			}

			delay, ok := retryDelay(res, attempt, time.Now())
			if !ok || mode == cacheRefresh || out.reported() || out.permanent {
				return out, err
			}

			if input.onDiag != nil {
				input.onDiag(diag.Event{Code: diag.RequestRetry, Turn: input.diagTurn, Request: input.diagRequest, Mode: input.diagMode, Outcome: diag.Retried, Reason: diag.HTTPReason, Status: res.StatusCode, Attempt: attempt + 2})
			}

			req, err = waitRetry(req, input, res.StatusCode, attempt, delay)
			if err != nil {
				return out, err
			}

			continue
		}

		sse := strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream")

		out, err = decodeHTTP(res.Body, m, mode == withTools, &limits, input.preview, sse)
		out.streamed = m.Responses || sse
		_ = res.Body.Close()

		if m.ChatGPT {
			out.limits = limits
		}

		// EOF can race cancellation. Keep reported usage, but don't offer a
		// retry for an answer the caller deliberately stopped.
		if err != nil && req.Context().Err() != nil {
			return out, req.Context().Err()
		}

		if err != nil && (m.Responses || sse) && mode != cacheRefresh && attempt < 2 && retryStreamError(err) {
			if input.onDiag != nil {
				input.onDiag(diag.Event{Code: diag.RequestRetry, Turn: input.diagTurn, Request: input.diagRequest, Mode: input.diagMode, Outcome: diag.Retried, Reason: diag.StreamReason, Attempt: attempt + 2})
			}

			prior = append(prior, out)
			out = completion{}

			if input.preview != nil {
				input.preview("")
			}

			req, err = waitRetry(req, input, 0, attempt, time.Second<<attempt)
			if err != nil {
				// No additional request was sent after the failed stream.
				out = prior[len(prior)-1]
				prior = prior[:len(prior)-1]

				return out, err
			}

			continue
		}

		return out, err
	}
}

// waitRetry repeats only the model request; tool execution remains owned by the agent.
func waitRetry(req *http.Request, input modelRequest, status, attempt int, delay time.Duration) (*http.Request, error) {
	if input.onRetry != nil {
		input.onRetry(RetryWait{Status: status, Attempt: attempt + 2, Until: time.Now().Add(delay)})
	}

	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-time.After(delay):
	}

	next := req.Clone(req.Context())

	body, err := req.GetBody()
	if err != nil {
		return nil, err
	}

	next.Body = body

	return next, nil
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
				anthropicUsage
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
		for _, code := range []string{failure.Error.Code, failure.Error.Type} {
			switch code {
			case "insufficient_quota", "usage_limit_reached", "usage_limit_exceeded", "invalid_api_key", "authentication_error", "context_length_exceeded":
				result.permanent = true
			}
		}

		u := failure.Usage
		if anthropic && (u.Input != nil || u.Output != nil) {
			usage := u.completion()
			usage.permanent = result.permanent
			result = usage
		} else if u.Input != nil || u.Output != nil {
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
					return result, RequestIssue{Kind: RetentionRejected, Detail: "provider HTTP 400 (prompt_cache_retention)"}
				}

				return result, RequestIssue{Kind: KeepaliveRejected, Detail: fmt.Sprintf("provider HTTP 400 (%s)", field)}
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

func decodeHTTP(body io.Reader, p provider, allowTools bool, limits *Limits, preview func(string), sse bool) (completion, error) {
	if p.Responses || sse {
		if p.Responses {
			return limits.streamResponses(body, allowTools, preview)
		}

		return streamMessages(body, p.Anthropic, allowTools, preview)
	}

	if p.Anthropic {
		var reply anthropicReply

		err := decodeJSON(body, &reply)
		if err != nil {
			err = errors.New("malformed Anthropic Messages response")
		}

		return reply.validate(allowTools, err)
	}

	var reply chatReply

	return reply.validate(allowTools, decodeJSON(body, &reply))
}

// Decode one JSON document without holding the undecoded body in memory.
func decodeJSON(body io.Reader, v any) error {
	dec := json.NewDecoder(body)
	if err := dec.Decode(v); err != nil {
		return err
	}

	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing data")
	}

	return nil
}

func (reply *completion) setUsage(input, output, cached *int) {
	reply.inputKnown = input != nil && *input >= 0
	reply.outputKnown = output != nil && *output >= 0

	reply.measured = reply.inputKnown && reply.outputKnown
	if reply.inputKnown {
		reply.promptTokens = *input
		if cached != nil && *cached >= 0 && *cached <= *input {
			reply.cached = cached
		}
	}

	if reply.outputKnown {
		reply.completionTokens = *output
	}
}
