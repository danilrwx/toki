// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"errors"
	"fmt"
	"strings"

	"github.com/danilrwx/toki/internal/agent"
)

// RequestError adds terminal-specific guidance without changing the cause or
// persisting commands and configuration advice in the session journal.
func RequestError(err error) error {
	var issue agent.RequestIssue
	if !errors.As(err, &issue) {
		return err
	}

	var hint string

	switch issue.Kind {
	case agent.ModelChanged:
		hint = "use /model or restart"
	case agent.SummaryTooLarge:
		hint = "try /archive first"
	case agent.ContextFull:
		hint = "try /context compact or /new"
	case agent.ExtendedDisabled:
		hint = "try /compact or /new"
	case agent.ContextSuspected:
		hint = "check /context"
	case agent.RateLimited:
		hint = "check /status"
	case agent.LoginRequired:
		hint = "check /login"
		if issue.Provider != "" {
			hint = "use /login " + issue.Provider
		}
	case agent.RetentionRejected:
		hint = "set cache.retention to auto"
	case agent.KeepaliveRejected:
		hint = "set cache.keepalive to false"
	default:
		return err
	}

	return fmt.Errorf("%w · %s", err, hint)
}

func SelectionWarning(err error) string {
	return "! Chat saved, but could not update the active chat: " + strings.Map(Clean, err.Error())
}
