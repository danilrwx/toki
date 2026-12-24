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
	"errors"
	"regexp"
	"strings"

	"github.com/danilrwx/toki/internal/proxyenv"
)

// BashEnv controls inheritance, not access to files or other processes.
type BashEnv struct {
	ModelKeys    map[string]bool `yaml:"-"`
	SkillCommand SkillLoader     `yaml:"-"`
	SkillDir     string          `yaml:"-"`
	HTTPProxy    string          `yaml:"-"`
	Inherit      string          `yaml:"inherit"`
	Allow        []string        `yaml:"allow"`
	Deny         []string        `yaml:"deny"`
}

var envPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*\*?|\*[A-Za-z0-9_]+)$`)

func (e BashEnv) Validate() error {
	switch e.Inherit {
	case "", "minimal", "none", "all":
	default:
		return errors.New("bash.inherit: expected minimal, none or all")
	}

	for _, patterns := range [][]string{e.Allow, e.Deny} {
		for _, pattern := range patterns {
			if !envPattern.MatchString(pattern) {
				return errors.New("bash.allow/deny: expected a variable name, PREFIX* or *SUFFIX")
			}
		}
	}

	return nil
}

func matchesEnv(name string, patterns []string) bool {
	for _, p := range patterns {
		if p == name || strings.HasSuffix(p, "*") && strings.HasPrefix(name, p[:len(p)-1]) || strings.HasPrefix(p, "*") && strings.HasSuffix(name, p[1:]) {
			return true
		}
	}

	return false
}

func (e BashEnv) build(parent []string, output string) []string {
	// A nil Env would make os/exec inherit everything, even in none mode.
	env := make([]string, 0, 8)

	minimal := e.Inherit == "minimal"
	if minimal && !matchesEnv("LANG", e.Allow) && !matchesEnv("LANG", e.Deny) {
		env = append(env, "LANG=C.UTF-8")
	}

	for _, pair := range proxyenv.Override(parent, e.HTTPProxy) {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || e.ModelKeys[name] || name == "TOKI_OUTPUT" || name == "TOKI_SKILLS" || matchesEnv(name, e.Deny) {
			continue
		}

		base := minimal && (name == "PATH" || name == "HOME" || name == "SSH_AUTH_SOCK" && value != "")
		if base || proxyenv.Contains(name) || e.Inherit == "" || e.Inherit == "all" || matchesEnv(name, e.Allow) {
			env = append(env, pair)
		}
	}

	if e.SkillDir != "" {
		env = append(env, "TOKI_SKILLS="+e.SkillDir)
	}

	if output != "" {
		env = append(env, "TOKI_OUTPUT="+output)
	}

	return env
}

func (a *Agent) SetBashEnv(env BashEnv) { a.bashEnv = env }
