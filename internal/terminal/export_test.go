// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danilrwx/toki/internal/agent"
)

func TestExport(t *testing.T) {
	var s agent.Session
	if err := json.Unmarshal([]byte(`{"messages":[{"role":"system","content":"private"},{"role":"user","content":"<script>unsafe"},{"role":"tool","content":"result-only"}]}`), &s); err != nil {
		t.Fatal(err)
	}

	var b strings.Builder
	if err := Export(&s, "html", "conversation", "", &b); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(b.String(), "private") || strings.Contains(b.String(), "result-only") || strings.Contains(b.String(), "<script>unsafe") || !strings.Contains(b.String(), "&lt;script&gt;unsafe") {
		t.Fatal(b.String())
	}

	b.Reset()

	if err := Export(&s, "markdown", "full", "", &b); err != nil || !strings.Contains(b.String(), "result-only") {
		t.Fatal(err, b.String())
	}

	path := filepath.Join(t.TempDir(), "chat.md")
	if Export(&s, "markdown", "conversation", path, nil) != nil || Export(&s, "markdown", "conversation", path, nil) == nil {
		t.Fatal("expected exclusive create")
	}
}
