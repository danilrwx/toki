package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/danilrwx/toki/internal/agent"
)

func TestClipboardImage(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	t.Setenv("OPENAI_API_KEY", "not-for-clipboard")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")

	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile("shot", data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"wl-paste", "osascript"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(`#!/bin/sh
[ -z "$OPENAI_API_KEY" ] || exit 1
case "$*" in *image/png*|*AppKit*) exec /bin/cat shot;; *) exit 1;; esac
`), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	want := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())

	for _, responses := range []bool{false, true} {
		t.Run(map[bool]string{true: "responses", false: "chat"}[responses], func(t *testing.T) {
			c := testChat(t)

			var requests atomic.Int32

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)

				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}

				field := "messages"
				needle := `"image_url":{"url":"` + want + `"}`

				if responses {
					field = "input"
					needle = `"image_url":"` + want + `"`
				}

				if !strings.Contains(string(body[field]), needle) || strings.Count(string(body[field]), want) != 1 {
					t.Error("missing or duplicated image")
				}

				if responses {
					_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}}`+"\n\n")
				} else {
					_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`)
				}
			}))
			defer server.Close()

			m := agent.Model{ID: "vision", URL: server.URL, Responses: responses, NoAuth: true}

			s, err := agent.OpenSession(home, false)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()

			c.agent, err = s.Start(m, "main", io.Discard, "")
			if err != nil {
				t.Fatal(err)
			}

			c.session = s
			cmd := c.key(tea.KeyMsg{Type: tea.KeyCtrlV})
			c.Update(cmd())

			if len(c.images) != 1 || !strings.Contains(c.View(), "[Image]") || s.HasTurns() {
				t.Fatal(c.View())
			}

			c.key(tea.KeyMsg{Type: tea.KeyEsc})

			if len(c.images) != 0 {
				t.Fatal("Esc kept image")
			}

			c.setInput("/paste")
			cmd = c.key(tea.KeyMsg{Type: tea.KeyEnter})
			c.Update(cmd())

			if len(c.images) != 1 {
				t.Fatal(c.View())
			}

			if !responses {
				c.setInput("why?")
			}

			cmd = c.key(tea.KeyMsg{Type: tea.KeyEnter})
			batch := cmd().(tea.BatchMsg)
			reply := batch[1]().(result)
			c.Update(reply)

			if reply.err != nil || len(c.images) != 0 || strings.Contains(c.View(), "base64") || !strings.Contains(c.View(), "[Image]") {
				t.Fatal(reply.err, c.View())
			}

			s.Close()

			saved, err := agent.OpenSession(home, true)
			if err != nil {
				t.Fatal(err)
			}
			defer saved.Close()

			a, err := saved.Start(m, "main", io.Discard, "")
			if err != nil {
				t.Fatal(err)
			}

			if _, err = a.Turn(t.Context(), "follow up"); err != nil || requests.Load() != 2 {
				t.Fatal(err, requests.Load())
			}
		})
	}

	if err := os.WriteFile("shot", []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}

	if readClipboard(t.Context()).err == nil {
		t.Fatal("accepted invalid data")
	}
}

func TestClipboardText(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", home)

	for _, name := range []string{"xclip", "pbpaste"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte("#!/bin/sh\ncase \"$*\" in *image/*) exit 1;; esac\nprintf 'hello world'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	c := testChat(t)
	cmd := c.key(tea.KeyMsg{Type: tea.KeyCtrlV})
	c.Update(cmd())

	if c.editor.Value() != "hello world" || len(c.images) != 0 {
		t.Fatal(c.View())
	}
}
