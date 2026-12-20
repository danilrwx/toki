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
	"fmt"

	"github.com/danilrwx/toki/internal/mcp"
)

// A rejected completion may still carry billable counters, never executable calls.
type completion struct {
	permanent  bool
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
	onRetry                        func(RetryWait)
	preview                        func(string)
	model                          generation
	history                        []message
	mode                           requestMode
	tools                          []mcp.Definition
	retention, cacheKey, promptKey string
	prefix                         prefixState
}

type completer interface {
	Complete(context.Context, modelRequest) (completion, error)
}

type requestMode uint8

const (
	textOnly requestMode = iota
	withTools
	cacheRefresh
	summarizing
)

func (a *Agent) complete(ctx context.Context, history []message, mode requestMode, defs []mcp.Definition, preview func(string)) (completion, error) {
	if a.contextPolicy.StandardLimit > 0 && !a.contextPolicy.AllowsExtended() {
		used, _ := a.ContextSize()
		if mode == summarizing {
			// This request contains only the older prefix, not the current working set.
			used = 0
		} else if n := a.session.projectedLen(); len(history) > n {
			used += estimateTokens(history[n:])
		}

		if a.contextPolicy.exceedsStandard(max(used, estimateTokens(history))) {
			return completion{}, diagnosticError{fmt.Errorf("extended context disabled · near %d input tokens · try /compact or /new", a.contextPolicy.StandardLimit)}
		}
	}

	if mode == summarizing {
		mode = textOnly
	}

	req := modelRequest{onRetry: a.onRetry, preview: preview, model: a.model, history: a.portableHistory(history), mode: mode, tools: defs, retention: a.Retention(), cacheKey: a.session.cacheKey, promptKey: a.session.promptKey(), prefix: a.prefix}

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

func (a *Agent) request(ctx context.Context, history []message, mode requestMode, extra []mcp.Definition, preview func(string)) (completion, error) {
	if preview != nil {
		defer preview("")
	}

	reply, err := a.complete(ctx, history, mode, extra, preview)
	if err == nil {
		a.record(reply)
	} else if reply.reported() {
		// A rejected reply was billed but never joined the working context.
		a.usageMu.Lock()
		a.account(reply)
		a.usageMu.Unlock()
	}

	return reply, err
}
