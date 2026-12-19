package agent

import (
	"errors"
	"regexp"
	"strings"
)

// BashEnv controls inheritance, not access to files or other processes.
type BashEnv struct {
	Inherit string   `yaml:"inherit"`
	Allow   []string `yaml:"allow"`
	Deny    []string `yaml:"deny"`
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

	minimal := e.Inherit == "" || e.Inherit == "minimal"
	if minimal && !matchesEnv("LANG", e.Allow) && !matchesEnv("LANG", e.Deny) {
		env = append(env, "LANG=C.UTF-8")
	}

	for _, pair := range parent {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || name == "TOKI_OUTPUT" || matchesEnv(name, e.Deny) {
			continue
		}

		base := minimal && (name == "PATH" || name == "HOME" || name == "SSH_AUTH_SOCK" && value != "")
		if base || e.Inherit == "all" || matchesEnv(name, e.Allow) {
			env = append(env, pair)
		}
	}

	if output != "" {
		env = append(env, "TOKI_OUTPUT="+output)
	}

	return env
}

func (a *Agent) SetBashEnv(env BashEnv) { a.bashEnv = env }
