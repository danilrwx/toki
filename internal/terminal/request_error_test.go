// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"errors"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/agent"
)

func TestRequestError(t *testing.T) {
	issue := agent.RequestIssue{Kind: agent.RetentionRejected, Detail: "provider HTTP 400"}

	err := RequestError(errors.Join(issue, errors.New("other")))
	if !errors.Is(err, issue) || !strings.Contains(err.Error(), "set cache.retention to auto") || strings.Contains(issue.Error(), "auto") {
		t.Fatal(err)
	}

	plain := errors.New("provider HTTP 400")
	if !errors.Is(RequestError(plain), plain) {
		t.Fatal("parsed a display string")
	}
}

func TestLocalRequestGuidance(t *testing.T) {
	for kind, hint := range map[agent.IssueKind]string{agent.ModelChanged: "/model", agent.SummaryTooLarge: "/archive"} {
		issue := agent.RequestIssue{Kind: kind, Detail: "reason"}
		if got := RequestError(issue); !errors.Is(got, issue) || !strings.Contains(got.Error(), hint) {
			t.Fatal(got)
		}
	}
}
