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
	"time"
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

	if prompts := slices.Collect(check("first line").RecentPrompts); !slices.Equal(prompts, []string{"next", "first  line"}) {
		t.Fatal(prompts)
	}

	write("session.json", fmt.Sprintf(`{"alias":"test","journal_bytes":%d,"title":"first line"}`, len(journal)))
	write("messages.jsonl", "truncated")

	if slices.Collect(check("first line").RecentPrompts) != nil {
		t.Fatal("accepted broken journal")
	}

	if got := promptTitle(strings.Repeat("я", 400)); got != strings.Repeat("я", 256)+"…" {
		t.Fatal(got)
	}
}

func TestResumeRecoversSelection(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	first := persistedAgent(t, home)
	second := persistedAgent(t, home)

	pointer := filepath.Join(first.session.root, "latest")
	if err := os.Remove(pointer); err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(pointer, 0o700); err != nil {
		t.Fatal(err)
	}

	latest := persistedAgent(t, home)
	if err := first.session.save(); err != nil {
		t.Fatal(err)
	}

	if err := second.session.save(); err != nil {
		t.Fatal(err)
	}
	// The selected chat is still locked. Never fall back to another one.
	if s, err := OpenSessionAt(home, home, true); err == nil {
		s.Close()
		t.Fatal("wrong fallback")
	}

	latest.session.Close()

	resumed, err := OpenSessionAt(home, home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()

	if resumed.ID() != latest.session.ID() {
		t.Fatal("background writes stole selection")
	}

	if err := os.Remove(pointer); err != nil {
		t.Fatal(err)
	}

	if _, err := resumed.Start(latest.config(), "test", nil, ""); err != nil {
		t.Fatal(err)
	}

	if err := resumed.SelectOpened(); err != nil {
		t.Fatal(err)
	}

	if id, err := os.ReadFile(pointer); err != nil || string(id) != resumed.ID() {
		t.Fatal("latest not repaired", err)
	}
}

func TestSessionLockContention(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	a := persistedAgent(t, home)
	a.session.Close()

	type opened struct {
		s   *Session
		err error
	}

	results := make(chan opened, 8)
	for range cap(results) {
		go func() { s, err := OpenSessionAt(home, home, true); results <- opened{s, err} }()
	}

	locks := 0

	for range cap(results) {
		r := <-results
		if r.err == nil {
			locks++

			t.Cleanup(r.s.Close)
		} else if !strings.Contains(r.err.Error(), "already open") {
			t.Error(r.err)
		}
	}

	if locks != 1 {
		t.Fatal("concurrent writers", locks)
	}
}

func TestReopenClosedSessionRequiresLock(t *testing.T) {
	s := persistedAgent(t, t.TempDir()).Session()
	id := s.ID()
	s.Close()

	if _, err := s.Start(Model{ID: "test"}, "test", nil, ""); err == nil || err.Error() != "session not locked" {
		t.Fatal("started closed session", err)
	}

	next, err := s.OpenSaved(id)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()

	if next == s || next.lock == nil {
		t.Fatal("returned closed session")
	}

	if _, err := s.OpenSaved(id); err == nil {
		t.Fatal("opened a locked session")
	}

	if err := next.Rename("Reopened"); err != nil {
		t.Fatal(err)
	}
}

func TestActivityOrderSurvivesClockSkewAndPointerLoss(t *testing.T) {
	home := t.TempDir()

	a, b := persistedAgent(t, home).session, persistedAgent(t, home).session
	if a.ID() > b.ID() {
		a, b = b, a
	}

	now := time.Now()
	for _, at := range []time.Time{now, now.Add(-time.Hour)} {
		if err := a.activateAt(now); err != nil {
			t.Fatal(err)
		}

		if err := b.activateAt(at); err != nil {
			t.Fatal(err)
		}

		if err := os.Remove(filepath.Join(a.root, "latest")); err != nil {
			t.Fatal(err)
		}

		if got, err := latestID(a.root); err != nil || got != b.ID() {
			t.Fatal(got, err)
		}
	}
}

func TestSelectionMigratesUnnumberedMarkers(t *testing.T) {
	home := t.TempDir()

	a, b := persistedAgent(t, home).session, persistedAgent(t, home).session
	for _, name := range []string{"latest", "activity-seq"} {
		if err := os.Remove(filepath.Join(a.root, name)); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now().Truncate(time.Second)

	for i, s := range []*Session{a, b} {
		path := filepath.Join(s.dir, "selected")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}

		at := now.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}

	if id, err := latestID(a.root); err != nil || id != b.ID() {
		t.Fatal("legacy", id, err)
	}

	if err := a.activateAt(now); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(a.root, "latest")); err != nil {
		t.Fatal(err)
	}

	if id, err := latestID(a.root); err != nil || id != a.ID() {
		t.Fatal("migration", id, err)
	}

	if got, err := sessionUpdated(a.dir); err != nil || !got.Equal(now) {
		t.Fatal(got, err)
	}
}

func TestSelectionInterruptedPointerUpdate(t *testing.T) {
	home := t.TempDir()
	a, b := persistedAgent(t, home).session, persistedAgent(t, home).session
	// Simulate interruption after publishing b's marker but before replacing latest.
	if err := writePrivate(a.root, "latest", []byte(a.ID())); err != nil {
		t.Fatal(err)
	}

	if got, err := latestID(a.root); err != nil || got != b.ID() {
		t.Fatal(got, err)
	}
}

func TestRecoverActivityCounter(t *testing.T) {
	for _, value := range []string{"broken", "1", ""} {
		t.Run(value, func(t *testing.T) {
			home := t.TempDir()

			a, b := persistedAgent(t, home).session, persistedAgent(t, home).session
			if err := writePrivate(a.root, "activity-seq", []byte(value)); err != nil {
				t.Fatal(err)
			}

			if err := a.activateAt(time.Unix(1, 0)); err != nil {
				t.Fatal(err)
			}

			n, err := readOrder(filepath.Join(a.dir, "selected"))

			old, _ := readOrder(filepath.Join(b.dir, "selected"))
			if err != nil || n <= old {
				t.Fatal(n, old, err)
			}
		})
	}
}

func TestRestoreBothActivityFiles(t *testing.T) {
	home := t.TempDir()

	a, b := persistedAgent(t, home).session, persistedAgent(t, home).session
	for name, value := range map[string]string{"latest": a.ID(), "activity-seq": "1"} {
		if err := writePrivate(a.root, name, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}

	if id, err := latestID(a.root); err != nil || id != b.ID() {
		t.Fatal("stale pair", id, err)
	}

	if err := a.activateAt(time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(a.root, "latest")); err != nil {
		t.Fatal(err)
	}

	if id, err := latestID(a.root); err != nil || id != a.ID() {
		t.Fatal("duplicate order", id, err)
	}
}

func TestRecentPromptsAcrossBlocks(t *testing.T) {
	first := `{"role":"user","content":"first"}` + "\n"

	last := `{"role":"user","content":"last"}` + "\n"
	for _, size := range []int{1, 32768, 100000} {
		journal := first + `{"role":"user","local_bash":true,"content":"local"}` + "\n" + `{"role":"tool","content":"` + strings.Repeat("w", size) + `"}` + "\n" + last

		var got []string

		recentPrompts(strings.NewReader(journal+last), int64(len(journal)), func(text string) bool { got = append(got, text); return true })

		if !slices.Equal(got, []string{"last", "first"}) {
			t.Fatal(size, got)
		}
	}
}

func TestLegacyPointerBeatsClockSkew(t *testing.T) {
	home := t.TempDir()

	a, b := persistedAgent(t, home).session, persistedAgent(t, home).session
	if err := os.Remove(filepath.Join(a.root, "activity-seq")); err != nil {
		t.Fatal(err)
	}

	for _, s := range []*Session{a, b} {
		if err := writePrivate(s.dir, "selected", nil); err != nil {
			t.Fatal(err)
		}
	}

	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(a.dir, "selected"), future, future); err != nil {
		t.Fatal(err)
	}

	if id, err := latestID(a.root); err != nil || id != b.ID() {
		t.Fatal("ignored legacy pointer", id, err)
	}
}

func TestInPlaceCounterRestorePreservesSelectedMarker(t *testing.T) {
	home := t.TempDir()
	a, b := persistedAgent(t, home).session, persistedAgent(t, home).session
	marker := filepath.Join(b.dir, "selected")

	before, err := readOrder(marker)
	if err != nil {
		t.Fatal(err)
	}

	for name, value := range map[string]string{"latest": a.ID(), "activity-seq": "1"} {
		if err := os.WriteFile(filepath.Join(a.root, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if got, err := readOrder(marker); err != nil || got != before {
		t.Fatal("counter restore overwrote selection", before, got, err)
	}

	if id, err := latestID(a.root); err != nil || id != b.ID() {
		t.Fatal(id, err)
	}

	if err := a.activateAt(time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}

	if got, err := readOrder(filepath.Join(a.dir, "selected")); err != nil || got <= before {
		t.Fatal(got, err)
	}
}
