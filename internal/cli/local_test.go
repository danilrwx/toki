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

package cli

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/danilrwx/toki/internal/agent"
)

func TestLocalCommands(t *testing.T) {
	root := t.TempDir()
	paths := appPaths{home: root, project: root, config: filepath.Join(root, "config"), cache: root}

	run := func(args ...string) (string, error) {
		t.Helper()

		var out bytes.Buffer

		err := paths.run(t.Context(), args, "dev", nil, &out, io.Discard)

		return out.String(), err
	}
	if _, err := run("config", "validate"); err == nil {
		t.Fatal("validated missing configuration")
	}

	if _, err := run("doctor"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(paths.config); !os.IsNotExist(err) {
		t.Fatal("inspection wrote configuration")
	}

	var requests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)

		_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"answer"}}],"usage":{"prompt_tokens":12,"completion_tokens":2}}`)
	}))
	defer server.Close()

	if err := os.Mkdir(paths.config, 0o700); err != nil {
		t.Fatal(err)
	}

	raw := "providers: {fixture: {base_url: " + server.URL + ", auth: none}}\nmcp: ignored\n"

	file := filepath.Join(paths.config, "config.yaml")
	if err := os.WriteFile(file, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := run("config", "validate"); err == nil {
		t.Fatal("accepted unknown field")
	}

	if err := os.WriteFile(file, []byte(strings.TrimSuffix(raw, "mcp: ignored\n")), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"doctor"}, {"config", "show"}, {"config", "validate"}, {"whoami"}, {"sessions", "list"}, {"usage", "--json"}, {"mcp", "login", "--help"}} {
		if output, err := run(args...); err != nil || strings.Contains(output, server.URL) {
			t.Fatal(args, output, err)
		}
	}

	if requests.Load() != 0 {
		t.Fatal("inspection made a provider request")
	}

	base, err := agent.OpenSessionAt(root, root, false)
	if err != nil {
		t.Fatal(err)
	}

	a, err := base.Start(agent.Model{ID: "test", URL: server.URL, NoAuth: true}, "test", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()

	if _, err := a.Turn(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}

	for _, period := range []string{"today", "week", "month", "all"} {
		report, err := run("usage", "--period", period, "--all-projects", "--json")
		if err != nil || !strings.Contains(report, `"sessions":1`) || !strings.Contains(report, `"projects":1`) {
			t.Fatal(period, err, report)
		}
	}

	id := base.ID()
	if _, err := run("sessions", "remove", id); err == nil {
		t.Fatal("removed a locked chat")
	}

	base.Close()

	if output, err := run("sessions", "--json", "export", id); err != nil || !strings.Contains(output, `"kind":"Assistant","text":"answer"`) {
		t.Fatal(output, err)
	}

	if output, err := run("usage", "--json"); err != nil || !strings.Contains(output, `"Input":12`) {
		t.Fatal(output, err)
	}

	if _, err := run("sessions", "prune", "--older-than", "1ns"); err != nil || !base.Saved() {
		t.Fatal("dry run deleted session", err)
	}

	paths.project = t.TempDir()
	if _, err := run("sessions", "remove", id); err == nil || !base.Saved() {
		t.Fatal("removed another project's session")
	}

	paths.project = root

	if _, err := run("sessions", "prune", "--older-than", "1ns", "--apply"); err != nil || base.Saved() {
		t.Fatal("prune did not remove session", err)
	}
}

func TestNoColor(t *testing.T) {
	c := testChat(t)
	c.cfg.noColor = true
	c.message("!", "warning")

	c.agent.Session().Alias = "main"
	if view := c.View(); strings.ContainsRune(view, '\x1b') || !strings.Contains(view, "warning") {
		t.Fatal("expected unstyled warning")
	}
}
