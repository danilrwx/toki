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
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkLongRequest(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()

	h := newHTTPModel(provider{URL: srv.URL, NoAuth: true}, b.TempDir())

	req := modelRequest{model: generation{ID: "test"}}
	for range 64 {
		req.history = append(req.history, message{Role: "user", Content: strings.Repeat("sample line\n", 2048)}, message{Role: "assistant", Content: "ok"})
	}

	req.history = append(req.history, message{Role: "user", Content: "image", Images: []string{"data:image/png;base64," + strings.Repeat("A", 2<<20)}})

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		if _, err := h.Complete(b.Context(), req); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkForkOutput(b *testing.B) {
	src, dst := b.TempDir(), b.TempDir()
	if err := os.WriteFile(filepath.Join(src, "sample.log"), make([]byte, 8<<20), 0o600); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		if err := copyOutputs(src, dst); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkReference(b *testing.B) {
	root := b.TempDir()

	s, err := OpenSessionAt(root, root, false)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()

	a, err := s.Start(Model{ID: "test"}, "test", nil, "")
	if err != nil {
		b.Fatal(err)
	}

	target, _, err := a.Branch(false, "")
	if err != nil {
		b.Fatal(err)
	}
	defer target.Close()

	text := strings.Repeat("sample ", 4096)
	for range 64 {
		s.Messages = append(s.Messages, message{Role: "user", Content: "test", Images: []string{text}}, message{Role: "tool", Content: text}, message{Role: "assistant", Content: text})
	}

	if err := s.save(); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		if _, err := target.Reference(s.ID()); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkArchivedProjection(b *testing.B) {
	s := Session{}
	for range 5000 {
		s.Messages = append(s.Messages, message{Role: "user", Images: []string{"fixture"}}, message{Role: "assistant", Content: "ok"})
	}

	s.Archived = []checkpointEntry{{Index: 2}, {Index: 9998}}

	for _, name := range []string{"full", "summarized"} {
		b.Run(name, func(b *testing.B) {
			if name == "summarized" {
				s.Summary = &contextSummary{FirstKept: 9900, Text: "prior"}
			}

			b.ReportAllocs()

			for b.Loop() {
				_ = s.projection()
			}
		})
	}
}

func BenchmarkRecentPrompts(b *testing.B) {
	record := `{"role":"user","content":"question"}` + "\n" + `{"role":"assistant","content":"` + strings.Repeat("a", 1024) + `"}` + "\n"
	r := strings.NewReader(strings.Repeat(record, 10000))

	b.ReportAllocs()

	for b.Loop() {
		n := 0

		recentPrompts(r, r.Size(), func(string) bool { n++; return n < 200 })

		if n != 200 {
			b.Fatal(n)
		}
	}
}
