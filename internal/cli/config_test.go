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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReloadAtomic(t *testing.T) {
	c := testChat(t)
	dir := c.workspace.Root
	c.cfg.paths = appPaths{home: dir, config: dir, project: dir, cache: dir}
	write := func(name, value string) {
		t.Helper()

		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	const config = "models:\n  main: {id: model-primary, url: 'https://example.test'}\nui: {show_bash: true}\n"
	write("config.yaml", config)
	write("mcp.yaml", "servers:\n  example: {command: fixture}\n")
	c.execute("/reload")

	if !c.expanded || len(c.cfg.servers) != 1 || c.workspace.Root != filepath.Join(dir, "skills") {
		t.Fatal(c.View())
	}

	write("config.yaml", strings.Replace(config, "true", "false", 1)+"#"+strings.Repeat("x", 4<<20))
	c.execute("/reload")

	if !c.expanded {
		t.Fatal("accepted oversized config during reload")
	}

	if _, err := c.cfg.paths.readConfig(c.cfg.path); err == nil {
		t.Fatal("accepted oversized config at startup")
	}

	write("config.yaml", strings.Replace(config, "true", "false", 1))
	write("mcp.yaml", "not: valid")
	c.execute("/reload")

	if !c.expanded || len(c.cfg.servers) != 1 {
		t.Fatal("partial reload")
	}

	write("mcp.yaml", "servers: {}")
	write("config.yaml", strings.Replace(config, "example.test", "other.test", 1))
	c.execute("/reload")

	if c.cfg.Models["main"].URL != "https://example.test" || len(c.cfg.servers) != 1 {
		t.Fatal("changed endpoint")
	}
}

func readConfig(config string) (configFile, error) {
	paths, err := localPaths()
	if err != nil {
		return configFile{}, err
	}

	return paths.readConfig(config)
}
