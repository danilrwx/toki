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
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

var (
	digits     = regexp.MustCompile(`[0-9]+`)
	patchStart = regexp.MustCompile(`(?m)^diff --git `)
	yamlStart  = regexp.MustCompile(`(?m)^ *- `)
)

// Only fold whole records. An annotation is a preview, not machine-readable data.
func ranges(command, text string) string {
	if strings.Contains(text, "{{n}}") || strings.Contains(text, "[Repeat ") || strings.Contains(text, "[End repeat]") {
		return text
	}

	var (
		rows            []string
		head, tail, sep string
	)

	switch {
	case strings.HasPrefix(text, "diff --git "):
		rows = blocks(text, patchStart)
	case strings.HasPrefix(command, "kubectl get "):
		switch {
		case strings.HasPrefix(strings.TrimSpace(text), "{") || strings.HasPrefix(strings.TrimSpace(text), "["):
			list := strings.TrimSpace(text)
			if list[0] == '{' {
				var doc struct {
					Items json.RawMessage `json:"items"`
				}
				if json.Unmarshal([]byte(list), &doc) != nil || len(doc.Items) == 0 {
					return text
				}

				list = string(doc.Items)
			}

			var items []json.RawMessage
			if json.Unmarshal([]byte(list), &items) != nil || len(items) < 4 {
				return text
			}

			for _, item := range items {
				rows = append(rows, string(item))
			}

			pos := strings.Index(text, list)
			head, tail, sep = text[:pos+1], text[pos+len(list)-1:], ","
		case yamlStart.MatchString(text):
			rows = blocks(text, yamlStart)
		default:
			rows = strings.SplitAfter(text, "\n")
		}
	case command == "docker ps" || strings.HasPrefix(command, "docker ps "):
		rows = strings.SplitAfter(text, "\n")
	case strings.HasPrefix(command, "rg "), strings.HasPrefix(command, "grep "):
		if strings.ContainsAny(command, "|;&\n") {
			return text
		}

		rows = strings.SplitAfter(text, "\n")
	default:
		return text
	}

	if len(rows) < 4 || len(rows) > 4096 || head+strings.Join(rows, sep)+tail != text {
		return text
	}

	for _, row := range rows {
		if len(row) > 8192 {
			return text
		}
	}

	var out []string

	for i := 0; i < len(rows); {
		j := i

		var (
			pattern string
			start   int
		)
		if i+3 < len(rows) {
			pattern, start = template(rows[i], rows[i+1])
			// The same expansion used by the reader must reconstruct every byte.
			for pattern != "" && j < len(rows) && strings.ReplaceAll(pattern, "{{n}}", strconv.Itoa(start+j-i)) == rows[j] {
				j++
			}
		}

		if j-i < 4 {
			out = append(out, rows[i])
			i++

			continue
		}

		marker := "[Repeat {{n}}=" + strconv.Itoa(start) + ".." + strconv.Itoa(start+j-i-1) + " inclusive"
		if sep == "," {
			marker += ", comma-separated"
		}

		out = append(out, marker+"]\n"+pattern+"[End repeat]\n")
		i = j
	}

	return head + strings.Join(out, sep) + tail
}

func blocks(text string, start *regexp.Regexp) []string {
	var rows []string

	last := 0
	for _, m := range start.FindAllStringIndex(text, -1) {
		if m[0] > last {
			rows = append(rows, text[last:m[0]])
		}

		last = m[0]
	}

	return append(rows, text[last:])
}

// Multiple occurrences may advance together. Other numbers stay literal.
func template(a, b string) (string, int) {
	left, right := digits.FindAllStringIndex(a, -1), digits.FindAllStringIndex(b, -1)
	if len(left) != len(right) {
		return "", 0
	}

	var buf strings.Builder

	last, start := 0, -1

	for i, x := range left {
		y := right[i]

		v, w := a[x[0]:x[1]], b[y[0]:y[1]]
		if v == w {
			continue
		}

		if len(v) > 8 {
			return "", 0
		}

		n, err := strconv.Atoi(v)
		if err != nil || strconv.Itoa(n+1) != w || start >= 0 && n != start {
			return "", 0
		}

		start = n

		buf.WriteString(a[last:x[0]])
		buf.WriteString("{{n}}")

		last = x[1]
	}

	if start < 0 {
		return "", 0
	}

	buf.WriteString(a[last:])

	return buf.String(), start
}
