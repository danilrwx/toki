// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTerminalNotifications(t *testing.T) {
	var out strings.Builder

	c := chat{terminal: &out, notices: notificationState{program: "WezTerm", focusKnown: true, focused: true}}
	c.notify(result{elapsed: time.Minute})
	c.notices.focused = false
	c.notify(result{elapsed: time.Minute, err: context.Canceled})
	c.notify(result{elapsed: time.Second})
	c.cancel = func() {}
	c.notify(result{elapsed: time.Minute})

	if out.Len() != 0 {
		t.Fatal(out.String())
	}

	c.cancel = nil
	c.notify(result{})
	c.notify(result{err: errors.New("private")})

	if got := out.String(); got != "\x1b]9;Toki · 2 tasks completed\a\x1b]9;Toki · Request failed\a" {
		t.Fatal(got)
	}
}
