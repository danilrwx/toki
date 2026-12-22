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
	"errors"
)

type retryPlan struct {
	canceled bool
	inputs   []Input
	limit    int
}

// A request that reached the journal already has its inputs and results.
// Continue from that exchange, never reconstruct or replay its tool calls.
func (a *Agent) retryRequest() *retryPlan {
	if a.retry != nil {
		return a.retry
	}

	s := a.session
	if len(s.Failures) == 0 {
		return nil
	}

	f := s.Failures[len(s.Failures)-1]
	if !f.Interrupted || f.After != len(s.Messages) || f.RetryOrigin != a.replayOrigin() {
		return nil
	}

	limit := a.turnLimits.interactive()
	if f.RanTool || f.AnswerOnly {
		limit = 1
	}

	return &retryPlan{limit: limit}
}

func (a *Agent) CanRetry() bool { return a.retryRequest() != nil }

func (a *Agent) Retry(ctx context.Context, steer func() []Input, preview func(string)) (string, error) {
	plan := a.retryRequest()
	if plan == nil {
		return "", errors.New("no failed model request to retry")
	}

	return a.turn(ctx, plan.inputs, steer, plan.limit, preview)
}

// TakeCanceledInputs hands a rolled-back batch back to the editor. Once
// claimed it must not also be available through a separate retry action.
func (a *Agent) TakeCanceledInputs() []Input {
	if a.retry == nil || !a.retry.canceled {
		return nil
	}

	inputs := a.retry.inputs
	a.retry = nil

	return inputs
}
