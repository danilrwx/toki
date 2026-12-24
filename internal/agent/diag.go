// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"errors"
	"net/url"

	"github.com/danilrwx/toki/internal/diag"
)

// OnDiagnostic installs a typed observer in development builds. It is never
// installed by a release build and receives no free-form text.
func (a *Agent) OnDiagnostic(fn diag.Observer) {
	a.diag = fn
	if fn != nil {
		a.diagEnabled.Store(true)
		return
	}

	a.diagEnabled.Store(false)
}

func (a *Agent) emitDiag(e diag.Event) {
	if a.diag == nil || !a.diagEnabled.Load() {
		return
	}

	if e.At.IsZero() {
		e.At = a.clock()
	}

	if e.Session == "" && a.session != nil && a.session.dir != "" {
		e.Session = a.session.ID()
	}

	a.diag(e)
}

func (a *Agent) nextDiag() int { return int(a.diagSeq.Add(1)) }

func (a *Agent) diagProtocol() diag.Protocol {
	switch {
	case a.provider.Anthropic:
		return diag.AnthropicProtocol
	case a.provider.Responses:
		return diag.ResponsesProtocol
	default:
		return diag.ChatProtocol
	}
}

func diagMode(mode requestMode) diag.Mode {
	switch mode {
	case withTools:
		return diag.ToolsMode
	case cacheRefresh:
		return diag.RefreshMode
	case summarizing:
		return diag.SummaryMode
	default:
		return diag.TextMode
	}
}

// diagFailure classifies an error without copying provider, transport or server text.
func diagFailure(err error) (diag.Outcome, diag.Reason) {
	if err == nil {
		return diag.OK, diag.NoReason
	}

	if errors.Is(err, context.Canceled) {
		return diag.Cancelled, diag.CancelReason
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return diag.Failed, diag.TimeoutReason
	}

	var issue RequestIssue
	if errors.As(err, &issue) {
		switch issue.Kind {
		case ContextFull:
			return diag.Failed, diag.ContextFullReason
		case ContextSuspected:
			return diag.Failed, diag.ContextSuspectedReason
		case ExtendedDisabled:
			return diag.Failed, diag.ExtendedDisabledReason
		case RateLimited:
			return diag.Failed, diag.RateLimitedReason
		case LoginRequired:
			return diag.Failed, diag.LoginRequiredReason
		case RetentionRejected:
			return diag.Failed, diag.RetentionRejectedReason
		case KeepaliveRejected:
			return diag.Failed, diag.KeepaliveRejectedReason
		case SummaryTooLarge:
			return diag.Failed, diag.SummaryTooLargeReason
		case ModelChanged:
			return diag.Failed, diag.ModelChangedReason
		}
	}

	var transport *url.Error
	switch {
	case errors.As(err, &transport):
		return diag.Failed, diag.TransportReason
	case errors.Is(err, errAgentCall):
		return diag.Failed, diag.RejectedReason
	case errors.Is(err, errRemote):
		return diag.Failed, diag.RemoteReason
	case errors.Is(err, errArguments):
		return diag.Failed, diag.ArgumentsReason
	default:
		return diag.Failed, diag.InternalReason
	}
}

func (a *Agent) diagCheckpoint(point diag.Point, active string) error {
	a.emitDiag(diag.Event{Code: diag.CheckpointStart, Point: point})

	if err := a.session.checkpoint(active); err != nil {
		outcome := diag.Failed

		reason := diag.InternalReason
		if errors.Is(err, context.Canceled) {
			outcome, reason = diag.Cancelled, diag.CancelReason
		}

		a.emitDiag(diag.Event{Code: diag.CheckpointFailed, Point: point, Outcome: outcome, Reason: reason})

		return err
	}

	a.emitDiag(diag.Event{Code: diag.CheckpointDone, Point: point, Outcome: diag.OK})

	return nil
}
