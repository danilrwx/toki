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
	"time"

	"github.com/danilrwx/toki/internal/diag"

	"github.com/danilrwx/toki/internal/mcp"
)

// A rejected completion may still carry billable counters, never executable calls.
type completion struct {
	started    time.Time
	prior      []completion // Failed stream attempts, in wire order.
	streamed   bool         // A response stream started, even if it reported no usage.
	permanent  bool
	cacheWrite int
	refresh    bool
	message
	cached                  *int
	promptTokens            int // Local usage metadata, never sent back to the provider.
	completionTokens        int
	measured                bool
	inputKnown, outputKnown bool

	limits Limits
	prefix prefixState
	report PrefixReport
}

func (r completion) reported() bool {
	return r.measured || r.inputKnown || r.outputKnown || r.promptTokens > 0 || r.completionTokens > 0 || r.cached != nil
}

type modelRequest struct {
	recapLimit                     int
	diagMode                       diag.Mode
	diagTurn                       int
	diagRequest                    int
	onDiag                         func(diag.Event)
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
	reviewing
)

func (p ContextPolicy) checkRequest(used int, history []message) error {
	if p.exceedsStandard(max(used, estimateTokens(history))) {
		return diagnosticError{RequestIssue{Kind: ExtendedDisabled, Detail: fmt.Sprintf("extended context disabled · near %d input tokens", p.StandardLimit)}}
	}

	return nil
}

func (a *Agent) complete(ctx context.Context, history []message, mode requestMode, defs []mcp.Definition, preview func(string)) (completion, error) {
	if a.contextPolicy.StandardLimit > 0 && !a.contextPolicy.AllowsExtended() {
		used, _ := a.ContextSize()
		if mode == summarizing {
			// This request contains only the older prefix, not the current working set.
			used = 0
		} else if mode == reviewing {
			// The previous request already counted the draft.
			used += estimateTokens(history[len(history)-1:])
		} else if n := a.session.projectedLen(); len(history) > n {
			used += estimateTokens(history[n:])
		}

		if err := a.contextPolicy.checkRequest(used, history); err != nil {
			return completion{}, err
		}
	}

	if (mode == withTools || mode == cacheRefresh) && a.session.hasArchivedScreenshots() {
		defs = append(defs, recallImageDefinition())
	}

	req := a.requestTemplate(history)
	if a.asides != nil && preview != nil {
		// Keep request-only corrections and the streaming callback out of /btw.
		a.publishAsideContext(req)
	}

	req.onRetry, req.preview, req.mode, req.tools = a.onRetry, preview, mode, defs

	return a.sendRequest(ctx, req)
}

func (a *Agent) requestTemplate(history []message) modelRequest {
	return modelRequest{mode: textOnly, diagTurn: int(a.diagTurn.Load()), model: a.model, history: a.portableHistory(history), retention: a.Retention(), cacheKey: a.session.cacheKey, promptKey: a.session.promptKey(), prefix: a.prefix}
}

func (a *Agent) sendRequest(ctx context.Context, req modelRequest) (completion, error) {
	if a.requestLimit > 0 {
		u := a.Stats().Total
		if u.Requests >= a.requestLimit {
			return completion{}, fmt.Errorf("agent request limit reached")
		}

		if a.costLimit > 0 && u.Requests > 0 && (!u.CostKnown || u.Cost >= a.costLimit) {
			return completion{}, fmt.Errorf("agent cost limit reached or cost unknown")
		}
	}

	history, imageErr := a.requestImages(ctx, req.history)
	if imageErr != nil {
		return completion{}, imageErr
	}

	req.history = history

	mode := req.diagMode
	if mode == diag.NoMode {
		mode = diagMode(req.mode)
	}

	req.diagMode = mode

	if req.mode == summarizing || req.mode == reviewing {
		req.mode = textOnly
	}

	req.diagRequest = a.nextDiag()

	turn := req.diagTurn
	if mode == diag.AsideMode || mode == diag.HandoffMode {
		turn = 0
	}

	req.onDiag = a.emitDiag
	protocol := a.diagProtocol()
	a.emitDiag(diag.Event{Code: diag.RequestStart, Turn: turn, Request: req.diagRequest, Mode: mode, Protocol: protocol, Tools: len(req.tools)})

	started := a.clock()
	reply, err := a.backend.Complete(ctx, req)
	reply.started = started

	outcome, reason := diagFailure(err)

	cached := 0
	if reply.cached != nil {
		cached = *reply.cached
	}

	a.emitDiag(diag.Event{Code: diag.RequestDone, Turn: turn, Request: req.diagRequest, Mode: mode, Protocol: protocol, Outcome: outcome, Reason: reason, Count: len(reply.Calls), Input: reply.promptTokens, Output: reply.completionTokens, Cached: cached})

	reply.refresh = req.mode == cacheRefresh
	if reply.limits != (Limits{}) {
		a.mergeLimits(reply.limits)
	}

	return reply, err
}

func (a *Agent) request(ctx context.Context, history []message, mode requestMode, extra []mcp.Definition, preview func(string)) (completion, error) {
	if preview != nil {
		defer preview("")
	}

	reply, err := a.complete(ctx, history, mode, extra, preview)
	if len(reply.prior) > 0 {
		a.usageMu.Lock()
		for _, attempt := range reply.prior {
			a.account(attempt, mode != reviewing)
		}
		a.usageMu.Unlock()
	}

	if err == nil && mode != reviewing {
		a.record(reply)
	} else if err == nil || reply.reported() || reply.streamed || len(reply.prior) > 0 {
		// Reviews and rejected replies are billed but do not replace the working context.
		a.usageMu.Lock()
		a.account(reply, mode != reviewing)
		a.usageMu.Unlock()
	}

	return reply, err
}
