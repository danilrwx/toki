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

// Exercise the real TUI without using the developer's config, shell or tmux server.
package gallery

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	binary = flag.String("tk", "../../tk", "path to the Toki executable")
	update = flag.Bool("update", false, "replace gallery files")
)

func mock(w http.ResponseWriter, r *http.Request) {
	var req struct{ Input []struct{ Role, Type string } }
	if r.URL.Path != "/v1/responses" || json.NewDecoder(r.Body).Decode(&req) != nil {
		http.Error(w, "unexpected request", 400)
		return
	}

	users, step := 0, 0

	for _, m := range req.Input {
		if m.Role == "user" {
			users++
		}

		if m.Type == "function_call_output" {
			step++
		}
	}

	if users > 1 { // Keep the worker busy while the queue is captured.
		select {
		case <-r.Context().Done():
		case <-time.After(15 * time.Second):
		}

		return
	}

	calls := []string{"cat retry.py", "python3 -B test_retry.py", `sed -i 's/attempt > limit/attempt >= limit/' retry.py`, "python3 -B test_retry.py"}

	const answer = "The retry loop allowed **one extra attempt**.\n\n```diff\n-    return attempt > limit\n+    return attempt >= limit\n```\n\n```python\n# Check the boundary directly.\nassert exhausted(3, limit=3), \"retry budget spent\"\n```\n\n`test_retry.py` now passes at the limit and on either side."

	item := map[string]any{"type": "message", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": answer}}}

	if step < len(calls) {
		args, _ := json.Marshal(map[string]string{"command": calls[step]})
		item = map[string]any{"type": "function_call", "name": "bash", "arguments": string(args), "call_id": fmt.Sprintf("cmd%d", step)}
	}

	cached := 0
	if step > 0 {
		cached = 3968 + step*128
	}

	data, _ := json.Marshal(item)

	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, `data: {"type":"response.completed","response":{"status":"completed","output":[%s],"usage":{"input_tokens":%d,"output_tokens":52,"input_tokens_details":{"cached_tokens":%d}}}}`+"\n\n", data, 4120+step*230, cached)
}

// Freeze wall-clock fields, the rotating activity phrase and the blinking cursor, not the TUI layout.
var (
	ansi         = regexp.MustCompile("\x1b\\[([0-9;]*)m")
	toolTime     = regexp.MustCompile(` +(\x1b\[[0-9;]*m)<?[0-9]+\.[0-9]s`)
	elapsed      = regexp.MustCompile(`\b\d+s((?:\x1b\[[0-9;]*m)* \((?:\x1b\[[0-9;]*m)*↑)`)
	age          = regexp.MustCompile(`\d+s ago`)
	next         = regexp.MustCompile(`next in \d+m\d+s +`)
	working      = regexp.MustCompile(`[·✧✦✶] [A-Za-z ']+…`)
	activityTime = regexp.MustCompile(`\(\d+s\)`)
)

func TestGallery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(mock))
	defer server.Close()

	const out = "../../docs/screenshots"
	if *update {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	frames := map[string]frame{}
	for _, queue := range []bool{false, true} {
		capture(t, server.URL, queue, frames)
	}

	for _, name := range []string{"chat", "settings", "appearance", "profile", "queue", "cache", "status", "statusline"} {
		checkArtifact(t, filepath.Join(out, "terminal-"+name+".png"), render(t, frames[name]))
	}

	checkArtifact(t, filepath.Join(out, "terminal-demo.cast"), renderCast(t, frames))
	dark, light := renderAnimation(t, frames)
	checkArtifact(t, filepath.Join(out, "terminal-demo.gif"), dark)
	checkArtifact(t, filepath.Join(out, "terminal-demo-light.gif"), light)

	chart := benchmarkChart(t)
	checkArtifact(t, "../../docs/assets/benchmark-pixel-light.svg", chart)

	// Keep the ibis pixels and the chart scales identical in both themes.
	night := strings.NewReplacer(
		"#304b43", "#f3ddba", "#708183", "#849bb0",
		"#535f5b", "#acb8c5", "#bdc9c4", "#45545a",
	)
	checkArtifact(t, "../../docs/assets/benchmark-pixel-dark.svg", []byte(night.Replace(string(chart))))

	ibis, err := os.ReadFile("../../docs/assets/mascot.svg")
	if err != nil {
		t.Fatal(err)
	}
	checkArtifact(t, "../../docs/assets/mascot-dark.svg", []byte(night.Replace(string(ibis))))
}

func checkArtifact(t *testing.T, file string, data []byte) {
	t.Helper()

	if *update {
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
	} else if current, err := os.ReadFile(file); err != nil || !bytes.Equal(data, current) {
		t.Errorf("%s is stale; run make screenshots", file)
	}
}

func capture(t *testing.T, url string, queue bool, frames map[string]frame) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "retry-demo")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("retry.py", "def exhausted(attempt, limit):\n    return attempt > limit\n")
	write("test_retry.py", "from retry import exhausted\nassert not exhausted(2, 3)\nassert exhausted(3, 3)\nassert exhausted(4, 3)\n")
	write("config.yaml", `default: openai-api/gpt-5.4
autonomy: {mode: normal}
providers:
  openai-api:
    api: openai-responses
    auth: none
    base_url: `+url+`/v1
    models:
      gpt-5.4: {reasoning_effort: medium, prices: {input: 1, cached: 0.1, output: 4}}
`)

	exe, err := filepath.Abs(*binary)
	if err != nil {
		t.Fatal(err)
	}

	if err = os.Symlink(exe, filepath.Join(dir, "tk")); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) *exec.Cmd {
		cmd := exec.Command("tmux", append([]string{"-S", dir + "/tmux", "-f", "/dev/null"}, args...)...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "TOKI_WELCOME=0", "TOKI_AUTO_UPDATE=0", "LANG=C.UTF-8", "TERM=xterm-256color", "PATH=/usr/bin:/bin"}

		return cmd
	}
	tmux := func(args ...string) string {
		t.Helper()

		data, err := run(args...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %s: %v: %s", args[0], err, data)
		}

		return string(data)
	}

	defer func() { _ = run("kill-server").Run() }()

	width, height := 90, demoHeight
	if queue {
		height = 21
	}

	tmux("new-session", "-d", "-x", strconv.Itoa(width), "-y", strconv.Itoa(height), "./tk", "--config", "config.yaml")

	resize := func(cols, rows int) {
		width = cols
		tmux("resize-window", "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows))
	}

	keys := func(args ...string) { tmux(append([]string{"send-keys"}, args...)...) }
	wait := func(markers ...string) frame {
		t.Helper()

		var text string

		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(40 * time.Millisecond) {
			raw := tmux("capture-pane", "-ep")
			text = ansi.ReplaceAllString(raw, "")
			ok := true

			for _, marker := range markers {
				if !strings.Contains(text, marker) {
					ok = false
					break
				}
			}

			if ok {
				return frame{raw, width}
			}
		}

		t.Fatalf("waiting for %q:\n%s", markers, text)

		return frame{}
	}
	ready := wait("gpt-5.4 · medium")
	const first, middle, last = "Fix the ", "off-by-one error ", "in the retry limit."
	const prompt = first + middle + last
	if queue {
		keys(prompt)
	} else {
		keys(first)
		frames["typing"] = wait("┃ Fix the")
		keys(middle)
		frames["typing-more"] = wait("┃ Fix the off-by-one error")
		keys(last)
	}

	draftPrompt := wait("┃ " + prompt)
	keys("Enter")
	reply := wait("now passes", "↑560/5K ↓52", "~1.9%/272K · ~$0.008503")

	test := exec.Command("python3", "-B", "test_retry.py")
	test.Dir = dir

	test.Env = []string{"HOME=" + dir, "PATH=/usr/bin:/bin"}
	if err := test.Run(); err != nil {
		t.Fatalf("demo repair failed: %v", err)
	}

	if queue {
		keys("Check the timeout path too. Start with the retry policy.", "Enter")
		wait("… (")
		keys("Add a regression test for zero retries.", "C-q", "Run the full test suite.", "C-q", "Keep the public API unchanged.", "Enter")

		wait("Queued: Run the full test suite.", "Keep the public API unchanged.")
		keys("M-Up")
		frames["queue"] = wait("Queue · Run the full test suite.", "Steering · Keep the public API unchanged.", "Tab Move")

		return
	}

	frames["ready"], frames["draft"], frames["reply"] = ready, draftPrompt, reply

	const draft = "Add a test for limit = 0. Keep the public API unchanged."
	keys("C-o")
	frames["inspect"] = wait("sed -i", "now passes", "Copy")
	keys(draft)
	frames["chat"] = wait("sed -i", "Fix the off-by-one", "┃ "+draft, "~$0.008503", "Copy")
	plain := ansi.ReplaceAllString(frames["chat"].raw, "")
	if !strings.Contains(plain, "\n  ▎ -    return attempt > limit\n  ▎ +    return attempt >= limit\n") {
		t.Error("the removed and added lines are not aligned")
	}

	for _, sgr := range []string{"31", "32", "33", "35"} {
		if !regexp.MustCompile(`\x1b\[(?:[0-9]+;)*` + sgr + `[;m]`).MatchString(frames["chat"].raw) {
			t.Errorf("chat capture has no syntax color SGR %s", sgr)
		}
	}

	keys("Escape")
	wait("┃", "gpt-5.4 · medium")
	keys("C-o", "C-l")
	resize(90, 15)
	keys("/settings", "Enter", "Down", "Down", "Down", "Down", "Down", "Down", "Down", "Down", "Down", "Down", "Down", "Down", "Down", "Down", "Down")

	frames["settings"] = wait("❯ Cache retention", "Keepalive delay")

	keys("Escape")
	resize(106, 28)
	wait("gpt-5.4 · medium")
	keys("/profile", "Enter", "Right")
	frames["profile"] = wait("Profiles · toki", "default (pi)", "Ctrl+L models")
	keys("Escape")
	wait("┃", "gpt-5.4 · medium")
	keys("/appearance", "Enter")
	frames["appearance"] = wait("Preview · Demo", "Customize", "Handle empty input.")
	keys("Escape")
	resize(102, 14)
	wait("gpt-5.4 · medium")
	keys("/cache", "Enter")

	frames["cache"] = wait("Retention · provider default", "expiration unknown", "Cache losses", "key stable · history append-only")
	keys("Escape")
	wait("gpt-5.4 · medium")
	keys("C-l")
	resize(90, 22)
	wait("gpt-5.4 · medium")
	keys("/status", "Enter")
	frames["status"] = wait("[ Session ]", "retry-demo", "Last turn", "Without reads", "~$0.008503")
	keys("Right", "Right")
	wait("[ 7 days ]", "All projects")
	for range 4 {
		keys("Down", "Down", "Down", "Down")
	}
	wait("[ 7 days ]", "All models", "23.2K", "6K")
	keys("Escape")
	wait("gpt-5.4 · medium")
	resize(90, 18)
	keys("/statusline", "Enter", "Down")
	frames["statusline"] = wait("Configure status line", "❯ [x] Reasoning", "Disabled", "Space Toggle", "gpt-5.4 · medium", "Git —", "Limits —")
	keys("Space")
	wait("❯ [ ] Reasoning")
	keys("Space")
	wait("❯ [x] Reasoning", "gpt-5.4 · medium")
}
