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

package terminal

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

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
	if err := WriteClipboard(t.Context(), text); err != nil {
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

		if err := WriteClipboard(t.Context(), text); err != nil {
			t.Fatal(err)
		}

		if got := ReadClipboard(t.Context()); got.Err != nil || got.Text != text {
			t.Fatal("wrong Xorg clipboard text", got.Err)
		}
	}
	check("Xorg xclip")

	if err := os.Remove(filepath.Join(dir, "xclip")); err != nil {
		t.Fatal(err)
	}

	check("Xorg xsel")
}

func TestMacClipboardUTF8Locale(t *testing.T) {
	t.Setenv("LANG", "C")
	t.Setenv("LC_ALL", "C")

	for _, name := range []string{"pbcopy", "pbpaste"} {
		env := clipboardCommand(t.Context(), []string{name}).Environ()
		for _, want := range []string{"LANG=en_US.UTF-8", "LC_ALL=en_US.UTF-8"} {
			if !slices.Contains(env, want) {
				t.Errorf("%s missing %s", name, want)
			}
		}
	}
}
