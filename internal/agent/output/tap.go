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

package output

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	tapTime    = regexp.MustCompile(`^  duration_ms: [0-9]+(?:\.[0-9]+)?$`)
	tapSummary = regexp.MustCompile(`^# duration_ms [0-9]+(?:\.[0-9]+)?$`)
)

// Recognize flat node:test TAP (including npm test). Reject diagnostics,
// skipped tests, unfamiliar records, and partial summaries.
func nodeTests(s string) string {
	prefix, body, ok := strings.Cut(s, "TAP version 13\n")
	if !ok || prefix != "" && !strings.HasSuffix(prefix, "\n") {
		return s
	}

	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	count := 0

	for len(lines) >= 6 && strings.HasPrefix(lines[0], "# Subtest: ") {
		name := strings.TrimPrefix(lines[0], "# Subtest: ")

		count++
		if lines[1] != "ok "+strconv.Itoa(count)+" - "+name ||
			lines[2] != "  ---" || !tapTime.MatchString(lines[3]) ||
			lines[4] != "  type: 'test'" || lines[5] != "  ..." {
			return s
		}

		lines = lines[6:]
	}

	n := strconv.Itoa(count)

	want := []string{
		"1.." + n, "# tests " + n, "# suites 0", "# pass " + n,
		"# fail 0", "# cancelled 0", "# skipped 0", "# todo 0",
	}
	if count == 0 || len(lines) != len(want)+1 || !slices.Equal(lines[:len(want)], want) ||
		!tapSummary.MatchString(lines[len(want)]) {
		return s
	}

	return prefix + "[node --test: " + n + " passed]\n" + lines[8] + "\n"
}
