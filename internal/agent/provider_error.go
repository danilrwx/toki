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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// RequestIssue carries only local or allowlisted diagnostic text. The client
// chooses how to explain corrective actions for its interface.
type RequestIssue struct {
	Kind     IssueKind
	Detail   string
	Provider string
}

type IssueKind uint8

const (
	ContextFull IssueKind = iota + 1
	ContextSuspected
	ExtendedDisabled
	RateLimited
	LoginRequired
	RetentionRejected
	KeepaliveRejected
	SummaryTooLarge
	ModelChanged
)

func (e RequestIssue) Error() string { return e.Detail }

var errContextFull = RequestIssue{Kind: ContextFull, Detail: "context limit exceeded"}

type providerFailure struct{ Code, Type, Param, Message string }

// Only expose known codes. Provider messages may echo credentials, input or
// tool arguments. Never use free-form text to authorize an automatic retry.
func (e providerFailure) diagnostic() error {
	for _, code := range []string{e.Code, e.Type} {
		switch code {
		case "context_length_exceeded", "context_window_exceeded", "input_too_long", "max_context_length_exceeded":
			return fmt.Errorf("%s: %w", code, errContextFull)
		case "rate_limit_exceeded", "rate_limit_error", "insufficient_quota", "usage_limit_reached", "usage_limit_exceeded", "too_many_requests":
			return RequestIssue{Kind: RateLimited, Detail: code}
		case "invalid_api_key", "authentication_error", "invalid_token", "token_expired":
			return RequestIssue{Kind: LoginRequired, Detail: code}
		case "invalid_prompt", "invalid_image", "invalid_value", "invalid_encrypted_content", "model_not_found", "unsupported_parameter", "server_error", "server_is_overloaded", "internal_error", "max_output_tokens", "content_filter", "safety_violation", "invalid_tool_call", "invalid_previous_response_id", "request_too_large", "invalid_request_error", "bad_request", "overloaded_error":
			return errors.New(code)
		}
	}

	if strings.Contains(strings.ToLower(e.Message), "context length") || strings.Contains(strings.ToLower(e.Message), "context window") {
		return RequestIssue{Kind: ContextSuspected, Detail: "possible context limit"}
	}

	return nil
}

func streamFailure(kind string, data, raw json.RawMessage) (completion, error) {
	partial, _ := completed(raw, false)
	if !partial.reported() {
		partial, _ = completed(data, false)
	}

	partial.message = message{}

	var d struct {
		Code     string
		Message  string
		Error    providerFailure
		Response struct {
			Error      providerFailure
			Incomplete struct{ Reason string } `json:"incomplete_details"`
		}
	}

	_ = json.Unmarshal(data, &d)
	for _, e := range []providerFailure{d.Response.Error, d.Error, {Code: d.Code, Message: d.Message}, {Code: d.Response.Incomplete.Reason}} {
		if err := e.diagnostic(); err != nil {
			return partial, diagnosticError{fmt.Errorf("OpenAI Responses: %w", err)}
		}
	}

	return partial, diagnosticError{fmt.Errorf("OpenAI Responses: %s (no recognized error code)", kind)}
}

// Only sanitized, locally formatted diagnostics may be copied into a session.
// Transport errors often contain the entire request URL, including credentials.
type diagnosticError struct{ error }

func (e diagnosticError) Unwrap() error { return e.error }

func safeFailure(err error) string {
	var (
		diagnostic diagnosticError
		transport  *url.Error
	)
	switch {
	case errors.Is(err, context.Canceled):
		return "Cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "Request timed out"
	case errors.As(err, &diagnostic):
		return diagnostic.Error()
	case errors.As(err, &transport):
		return "Provider connection failed"
	case errors.Is(err, errDelegationDisabled):
		return "Agent delegation disabled"
	case errors.Is(err, errAgentLimit):
		return "Agent turn limit reached"
	case errors.Is(err, errAgentCall):
		return "Invalid agent call"
	case errors.Is(err, errRemote):
		return "Invalid MCP call"
	case errors.Is(err, errArguments):
		return "Invalid Bash arguments"
	default:
		return "Turn failed"
	}
}
