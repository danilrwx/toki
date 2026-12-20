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
	"fmt"
	"strings"
	"testing"
)

func TestRanges(t *testing.T) {
	for _, tc := range []struct{ cmd, head, record, sep, tail string }{
		{"kubectl get pods", "NAME STATUS\n", "worker-%d Running 0 restarts\n", "", ""},
		{"kubectl get pods -o json", `{"items":[`, `{"name":"worker-%d","status":"Running"}`, ",", "]}\n"},
		{"kubectl get pods -o yaml", "items:\n", "  - name: worker-%d\n    status: Running\n", "", ""},
		{"docker ps", "", "worker-%d Running 0 restarts\n", "", ""},
		{"cat mr.diff", "", "diff --git a/client%[1]d b/client%[1]d\n+worker-%[1]d Running\n", "", ""},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			var rows []string

			for i := 1; i <= 55; i++ {
				row := fmt.Sprintf(tc.record, i)
				if i == 7 {
					row = strings.Replace(row, "Running", "Pending", 1)
				}

				if i == 39 {
					row = strings.Replace(row, "Running", "CrashLoopBackOff", 1)
				}

				rows = append(rows, row)
			}

			text := tc.head + strings.Join(rows, tc.sep) + tc.tail

			got := Preview(tc.cmd, text)
			for _, want := range []string{"1..6 inclusive", "8..38 inclusive", "40..55 inclusive", rows[6], rows[38]} {
				if !strings.Contains(got, want) {
					t.Fatalf("missing %q in %s", want, got)
				}
			}

			if Preview(tc.cmd+" # raw", text) != text {
				t.Fatal("raw changed")
			}
		})
	}
}

func TestRangesBypass(t *testing.T) {
	var b strings.Builder
	for i := range 50 {
		fmt.Fprintf(&b, "worker-%04d Running\n", i)
	}

	for _, s := range []string{b.String(), "[Repeat x]\n" + b.String(), "{bad json\n" + b.String()} {
		if Preview("kubectl get pods", s) != s {
			t.Fatal("changed unrecognized format")
		}
	}
}
