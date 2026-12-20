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

// Package output shortens complete tool results without reading or writing files.
package output

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Keep both ends of a run. Include line endings in the equality check.
func foldRuns(text string) string {
	lines := strings.SplitAfter(text, "\n")

	var b strings.Builder

	for i := 0; i < len(lines); {
		j := i + 1
		for j < len(lines) && lines[j] == lines[i] {
			j++
		}

		if j-i >= 5 && (j-i-2)*len(lines[i]) > 40 {
			b.WriteString(lines[i])
			fmt.Fprintf(&b, "[%d identical lines omitted]\n", j-i-2)
			b.WriteString(lines[i])
		} else {
			for _, line := range lines[i:j] {
				b.WriteString(line)
			}
		}

		i = j
	}

	return b.String()
}

var (
	color       = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	goEmpty     = regexp.MustCompile(`^\?[ \t]+\S+[ \t]+\[no test files\]$`)
	goPass      = regexp.MustCompile(`^ok[ \t]+\S+[ \t]+(?:[0-9]+\.[0-9]+s|\(cached\))$`)
	progress    = regexp.MustCompile(`^(Downloading|Building|Progress) (100|[0-9]{1,2})%$`)
	testCommand = regexp.MustCompile(`^(go test|node --test|npm (?:run )?test)(?: [a-zA-Z0-9_./=+-]+)*$`)
)

// Preview returns a preview or the original text if savings are small. Callers
// must keep the original available and bypass errors and partial results.
func Preview(command, text string) string {
	command = strings.TrimSpace(command)
	if len(text) < 512 || strings.ContainsAny(text, "\x00\uFFFD") || !utf8.ValidString(text) || strings.HasSuffix(command, " # raw") {
		return text
	}

	if preview := ranges(command, text); len(text)-len(preview) >= 192 {
		return preview
	}

	if strings.Contains(command, "git diff") || strings.Contains(text, "diff --git ") || strings.HasPrefix(command, "kubectl ") || strings.HasPrefix(command, "docker ps") {
		return text
	}

	s := color.ReplaceAllString(text, "")

	switch {
	case command == "git status --short" || command == "git status -s":
		s = status(s)
	case testCommand.MatchString(command):
		if strings.HasPrefix(command, "go test") {
			s = goTests(s)
		} else {
			s = nodeTests(s)
		}
	default:
		s = foldRuns(foldProgress(s))
		if strings.Contains(s, "Z INFO ") || strings.Contains(s, "Z DEBUG ") {
			s = foldLogTimes(s)
		}
	}

	if len(text)-len(s) < 192 {
		return text
	}

	return s
}

// Preserve all names, ordering, and tracked changes. Only group simple paths.
func status(text string) string {
	var (
		b     strings.Builder
		paths []string
	)

	flush := func() {
		if len(paths) > 0 {
			fmt.Fprintf(&b, "?? (%d untracked): %s\n", len(paths), strings.Join(paths, " "))
			paths = nil
		}
	}

	for line := range strings.SplitAfterSeq(text, "\n") {
		name, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "?? ")
		if ok && name != "" && !strings.ContainsAny(name, " \t\r\"\\") {
			paths = append(paths, name)
			continue
		}

		flush()
		b.WriteString(line)
	}

	flush()

	return b.String()
}

func goTests(s string) string {
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	empty := 0

	for _, line := range lines {
		switch {
		case goEmpty.MatchString(line):
			empty++
		case !goPass.MatchString(line):
			return s
		}
	}

	if empty > 0 {
		return fmt.Sprintf("[go test: %d packages passed, %d without test files]\n", len(lines)-empty, empty)
	}

	return fmt.Sprintf("[go test: %d packages passed]\n", len(lines))
}

// Fold only complete, monotonically increasing progress runs. Never discard
// arbitrary text preceding a carriage return (it may contain a diagnostic).
func foldProgress(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}

	var b strings.Builder

	start, end, prev := 0, 0, -1
	label := ""

	for i := 0; i < len(s); {
		j := strings.IndexAny(s[i:], "\r\n")
		if j < 0 {
			break
		}

		j += i

		match := progress.FindStringSubmatch(s[i:j])
		if len(match) == 0 {
			prev = -1
		} else {
			n, _ := strconv.Atoi(match[2])
			if prev < 0 || match[1] != label || n <= prev {
				start = i
			}

			label, prev = match[1], n
			if n == 100 && i-start > 64 {
				b.WriteString(s[end:start])
				b.WriteString("[progress omitted] ")

				end = i
			}
		}

		i = j + 1
	}

	b.WriteString(s[end:])

	return b.String()
}

// Keep both timestamps at the ends of each run. A clock reversal, a new
// severity or even one changed byte of the message starts a new run.
func foldLogTimes(text string) string {
	var out strings.Builder

	lines := strings.SplitAfter(text, "\n")

	var (
		previous time.Time
		body     string
	)

	start := 0
	flush := func(end int) {
		if end-start >= 5 {
			out.WriteString(lines[start])
			fmt.Fprintf(&out, "[%d repeated log entries omitted; timestamps differ]\n", end-start-2)
			out.WriteString(lines[end-1])
		} else {
			for _, line := range lines[start:end] {
				out.WriteString(line)
			}
		}

		start = end
	}

	for i, line := range lines {
		stamp, msg, _ := strings.Cut(line, " ")

		var at time.Time
		if strings.HasSuffix(stamp, "Z") && (strings.HasPrefix(msg, "INFO ") || strings.HasPrefix(msg, "DEBUG ")) && strings.HasSuffix(line, "\n") {
			at, _ = time.Parse(time.RFC3339Nano, stamp)
		}

		if previous.IsZero() || msg != body || !at.After(previous) {
			flush(i)
		}

		previous, body = at, msg
	}

	flush(len(lines))

	return out.String()
}
