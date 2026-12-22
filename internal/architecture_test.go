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

package internal_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Keep the runtime independent of the UI and external SDKs behind adapters.
// Integration tests may import other packages, but must never swap global HTTP state.
func TestPackageBoundaries(t *testing.T) {
	allowed := map[string][]string{
		"cli":          {"agent", "config", "diag", "mcp", "skills", "terminal", "tui", "update"},
		"config":       {"agent", "auth", "mcp", "theme"},
		"tui":          {"agent", "codex", "config", "diag", "diag", "mcp", "skills", "terminal", "theme", "update"},
		"terminal":     {"agent", "mcp", "theme", "update"},
		"codex":        {"agent", "proxyenv"},
		"agent":        {"agent/output", "diag", "auth", "filelock", "mcp", "proxyenv"},
		"agent/output": {},
		"mcp":          {"auth", "diag", "proxyenv"},
		"proxyenv":     {},
		"theme":        {},
		"skills":       {},
		"auth":         {"filelock", "diag"},
		"filelock":     {},
		"update":       {"diag"},
		"diag":         {},
	}

	var files []string

	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() && entry.Name() == "testdata" {
			return filepath.SkipDir
		}

		if !entry.IsDir() && filepath.Dir(path) != "." && strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}

		return nil
	})
	if err != nil || len(files) == 0 {
		t.Fatal("cannot find internal packages", err)
	}

	for _, path := range files {
		pkg := filepath.ToSlash(filepath.Dir(path))
		if _, ok := allowed[pkg]; !ok {
			t.Errorf("%s: declare allowed dependencies for %s", path, pkg)
		}

		fset := token.NewFileSet()

		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}

		httpName := ""

		for _, spec := range f.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}

			if name == "net/http" {
				httpName = "http"
				if spec.Name != nil {
					httpName = spec.Name.Name
				}
			}

			if strings.HasSuffix(path, "_test.go") {
				continue
			}

			if dep, ok := strings.CutPrefix(name, "github.com/danilrwx/toki/internal/"); ok && !slices.Contains(allowed[pkg], dep) {
				t.Errorf("%s: unexpected dependency on %s", path, dep)
			}

			if pkg == "agent/output" && (name == "os" || strings.HasPrefix(name, "os/") || name == "net" || strings.HasPrefix(name, "net/")) {
				t.Errorf("%s: output filters must not access the filesystem or network", path)
			}

			if strings.HasPrefix(name, "github.com/charmbracelet/") || name == "github.com/atotto/clipboard" {
				if pkg != "tui" && pkg != "terminal" && (pkg != "cli" || name != "github.com/charmbracelet/x/term") {
					t.Errorf("%s: unexpected terminal dependency %s", path, name)
				}

				if pkg != "tui" && (strings.Contains(name, "/bubbletea") || strings.Contains(name, "/bubbles/")) {
					t.Errorf("%s: interactive widgets belong in tui", path)
				}
			}

			if pkg != "cli" && strings.HasPrefix(name, "github.com/urfave/cli/") {
				t.Errorf("%s: command parsing belongs in cli", path)
			}

			if pkg != "mcp" && pkg != "auth" && strings.HasPrefix(name, "github.com/modelcontextprotocol/") {
				t.Errorf("%s: use the MCP adapter", path)
			}
		}

		if httpName == "" {
			continue
		}

		ast.Inspect(f, func(n ast.Node) bool {
			if assign, ok := n.(*ast.AssignStmt); ok {
				for _, lhs := range assign.Lhs {
					sel, ok := lhs.(*ast.SelectorExpr)
					if !ok {
						continue
					}

					id, ok := sel.X.(*ast.Ident)
					if ok && id.Name == httpName && (sel.Sel.Name == "DefaultTransport" || sel.Sel.Name == "DefaultClient") {
						t.Errorf("%s: inject an HTTP transport per instance", fset.Position(sel.Pos()))
					}
				}
			}

			return true
		})
	}
}
