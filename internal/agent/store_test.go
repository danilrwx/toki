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

	s := Session{dir: dir}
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
