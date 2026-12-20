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

package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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
	t.Setenv("DISPLAY", "")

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

			s, err := agent.OpenSessionAt(home, ".", false)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()

			c.agent, err = s.Start(m, "main", nil, "")
			if err != nil {
				t.Fatal(err)
			}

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

			saved, err := agent.OpenSessionAt(home, ".", true)
			if err != nil {
				t.Fatal(err)
			}
			defer saved.Close()

			a, err := saved.Start(m, "main", nil, "")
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

func TestImagesWhileWorking(t *testing.T) {
	const (
		steerImage  = "data:image/png;base64,QQ=="
		queuedImage = "data:image/png;base64,Qg=="
	)

	for _, responses := range []bool{false, true} {
		t.Run(map[bool]string{true: "responses", false: "chat"}[responses], func(t *testing.T) {
			c := testChat(t)

			started, release := make(chan struct{}), make(chan struct{})

			var count atomic.Int32

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := count.Add(1)

				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}

				field := "messages"
				if responses {
					field = "input"
				}

				var fields map[string]json.RawMessage
				if err := json.Unmarshal(raw, &fields); err != nil {
					t.Error(err)
					return
				}

				var msgs []json.RawMessage
				if err := json.Unmarshal(fields[field], &msgs); err != nil {
					t.Error(err)
					return
				}

				if n == 1 {
					close(started)

					select {
					case <-release:
					case <-r.Context().Done():
						return
					}

					if responses {
						_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","call_id":"a","name":"bash","arguments":"{\"command\":\"echo stale\"}"}]}}`+"\n\n")
					} else {
						_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo stale\"}"}}]}}]}`)
					}

					return
				}

				last := string(msgs[len(msgs)-1])
				if n == 2 && (!strings.Contains(last, steerImage) || !strings.Contains(last, "check this") || strings.Contains(string(raw), queuedImage) || !strings.Contains(string(raw), "Skipped:")) {
					t.Error("steering payload")
				}

				if n == 3 && (!strings.Contains(last, queuedImage) || !strings.Contains(last, imagePrompt) || strings.Contains(last, steerImage)) {
					t.Error("queued payload")
				}

				if strings.Count(string(raw), steerImage) != 1 {
					t.Error("missing or duplicated steering image")
				}

				if responses {
					_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}}`+"\n\n")
				} else {
					_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`)
				}
			}))
			defer server.Close()

			c.agent = agent.New(agent.Model{ID: "vision", URL: server.URL, Responses: responses, NoAuth: true}, nil, "")

			c.agent.Session().Alias = "main"

			start := c.runTurn(agent.Input{Text: "start"})
			defer c.cancel()

			done := make(chan tea.Msg, 1)
			go func() { done <- start() }()

			select {
			case <-started:
			case <-done:
				t.Fatal("turn ended before mock request")
			}

			c.setInput("/paste")

			if c.key(tea.KeyMsg{Type: tea.KeyEnter}) == nil || !c.pasting {
				t.Fatal("paste command blocked")
			}

			c.Update(clipboardResult{image: steerImage})
			c.setInput("check this")
			c.key(tea.KeyMsg{Type: tea.KeyEnter})

			if c.key(tea.KeyMsg{Type: tea.KeyCtrlV}) == nil || !c.pasting {
				t.Fatal("Ctrl+V blocked")
			}

			c.key(tea.KeyMsg{Type: tea.KeyCtrlQ})

			if len(c.queue) != 0 || c.editor.Value() != "" {
				t.Fatal("queued before clipboard finished")
			}

			c.Update(clipboardResult{image: queuedImage})
			c.key(tea.KeyMsg{Type: tea.KeyCtrlQ})

			if len(c.images) != 0 || !strings.Contains(c.View(), "Queued: [Image]") || strings.Contains(c.View(), "base64") {
				t.Fatal("bad queue preview")
			}

			close(release)

			for msg := <-done; ; {
				reply := msg.(result)
				if reply.err != nil {
					t.Fatal(reply.err)
				}

				_, cmd := c.Update(reply)
				if cmd == nil {
					break
				}

				msg = cmd()
			}

			if count.Load() != 3 {
				t.Fatal(count.Load())
			}
		})
	}
}

func TestPendingImageRecovery(t *testing.T) {
	c := testChat(t)

	_ = c.send("start")
	defer c.cancel()

	c.Update(clipboardResult{image: "first"})
	c.key(tea.KeyMsg{Type: tea.KeyEsc})

	if c.stopping || len(c.images) != 0 {
		t.Fatal("Esc cancelled turn instead of removing image")
	}

	c.Update(clipboardResult{image: "first"})
	c.setInput("one")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(clipboardResult{image: "second"})
	c.setInput("/queue two")
	c.key(tea.KeyMsg{Type: tea.KeyEnter})
	c.Update(clipboardResult{image: "draft"})
	c.Update(result{err: context.Canceled})

	if strings.Join(c.images, ",") != "first,second,draft" || c.editor.Value() != "one\ntwo" {
		t.Fatal("pending attachments not restored")
	}
}

func TestWriteClipboardBridge(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("HOME", dir)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("FIXTURE_SECRET", "private")

	for _, name := range []string{"wl-copy", "pbcopy"} {
		script := `#!/bin/sh
[ -z "$FIXTURE_SECRET" ] || exit 1
/bin/cat > "$HOME/clipboard"
`
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	const text = "one\nдва"
	if err := writeClipboard(t.Context(), text); err != nil {
		t.Fatal(err)
	}

	if data, err := os.ReadFile(filepath.Join(dir, "clipboard")); err != nil || string(data) != text {
		t.Fatal("bridge did not receive selection", err)
	}
}

func TestXorgClipboard(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS uses its native pasteboard")
	}

	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("HOME", dir)
	t.Setenv("DISPLAY", ":42")
	t.Setenv("XAUTHORITY", dir+"/xauth")
	t.Setenv("WAYLAND_DISPLAY", "")

	scripts := map[string]string{
		"wl-copy":  "#!/bin/sh\nexit 0\n", // Would swallow the selection if tried first.
		"wl-paste": "#!/bin/sh\ncase \"$*\" in *image/*) exit 1 ;; esac\nprintf wrong\n",
		"xclip": `#!/bin/sh
[ "$DISPLAY" = :42 ] && [ "$XAUTHORITY" = "$HOME/xauth" ] || exit 1
case "$*" in
 *image/*) exit 1 ;;
 *-in*) /bin/cat > "$HOME/clipboard" ;;
 *-out*) /bin/cat "$HOME/clipboard" ;;
 *) exit 1 ;;
esac
`,
		"xsel": `#!/bin/sh
[ "$DISPLAY" = :42 ] && [ "$XAUTHORITY" = "$HOME/xauth" ] || exit 1
case "$*" in
 *--input*) /bin/cat > "$HOME/clipboard" ;;
 *--output*) /bin/cat "$HOME/clipboard" ;;
 *) exit 1 ;;
esac
`,
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	check := func(text string) {
		t.Helper()

		if err := writeClipboard(t.Context(), text); err != nil {
			t.Fatal(err)
		}

		if got := readClipboard(t.Context()); got.err != nil || got.text != text {
			t.Fatal("wrong Xorg clipboard text", got.err)
		}
	}
	check("Xorg xclip")

	if err := os.Remove(filepath.Join(dir, "xclip")); err != nil {
		t.Fatal(err)
	}

	check("Xorg xsel")
}
