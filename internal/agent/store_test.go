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
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSessionIndex(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "chat-1")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	s := Session{root: filepath.Dir(dir), dir: dir}
	write := func(name, text string) {
		t.Helper()

		if err := writePrivate(dir, name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(title string) Summary {
		t.Helper()

		list, err := s.List()
		if err != nil || len(list) != 1 || list[0].Title != title {
			t.Fatal(err, list)
		}

		return list[0]
	}

	const first = `{"role":"user","content":"first  line"}`
	write("session.json", `{"alias":"test","messages":[`+first+`]}`)
	check("first line")

	journal := first + "\n" + `{"role":"tool","content":"hidden"}` + "\n" + `{"role":"user","content":"next"}` + "\n"
	write("messages.jsonl", journal+`{"role":"user","content":"uncommitted"}`)
	write("session.json", fmt.Sprintf(`{"alias":"test","journal_bytes":%d}`, len(journal)))

	if prompts := check("first line").Prompts(); !slices.Equal(prompts, []string{"first  line", "next"}) {
		t.Fatal(prompts)
	}

	write("session.json", fmt.Sprintf(`{"alias":"test","journal_bytes":%d,"title":"first line"}`, len(journal)))
	write("messages.jsonl", "truncated")

	if check("first line").Prompts() != nil {
		t.Fatal("accepted broken journal")
	}

	if got := promptTitle(strings.Repeat("я", 400)); got != strings.Repeat("я", 256)+"…" {
		t.Fatal(got)
	}
}
