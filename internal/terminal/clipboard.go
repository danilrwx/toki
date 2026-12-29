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
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const imageLimit = 8 << 20

type ClipboardResult struct {
	Text, Image string
	Err         error
}

// JXA wraps a missing pasteboard type in a truthy nil object. Check isNil
// explicitly so JPEG and TIFF work even when no PNG was advertised.
const pasteboardImage = `ObjC.import('AppKit');
const p = $.NSPasteboard.generalPasteboard;
let data = p.dataForType($.NSPasteboardTypePNG);
if (data.isNil()) data = p.dataForType('public.jpeg');
if (data.isNil()) {
    const tiff = p.dataForType($.NSPasteboardTypeTIFF);
    if (!tiff.isNil()) {
        const rep = $.NSBitmapImageRep.imageRepWithData(tiff);
        if (!rep.isNil() && rep.pixelsWide * rep.pixelsHigh <= 40000000)
            data = rep.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $.NSDictionary.dictionary);
    }
}
if (!data.isNil()) $.NSFileHandle.fileHandleWithStandardOutput.writeData(data);`

// Probe explicit image targets even without DISPLAY: remote clipboard bridges
// can expose wl-paste or xclip without running a local display server.
func ReadClipboard(parent context.Context) ClipboardResult {
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()

	images := [][]string{
		{"wl-paste", "--no-newline", "--type", "image/png"},
		{"xclip", "-selection", "clipboard", "-out", "-target", "image/png"},
		{"wl-paste", "--no-newline", "--type", "image/jpeg"},
		{"xclip", "-selection", "clipboard", "-out", "-target", "image/jpeg"},
	}
	texts := [][]string{
		{"wl-paste", "--no-newline", "--type", "text"},
		{"xclip", "-selection", "clipboard", "-out"},
		{"xsel", "--output", "--clipboard"},
		{"termux-clipboard-get"},
		{"powershell.exe", "Get-Clipboard"},
	}

	if x11Clipboard() {
		images[0], images[1] = images[1], images[0]
		images[2], images[3] = images[3], images[2]
		texts[0], texts[1], texts[2] = texts[1], texts[2], texts[0]
	}

	if runtime.GOOS == "darwin" {
		images = [][]string{{"osascript", "-l", "JavaScript", "-e", pasteboardImage}}
		texts = [][]string{{"pbpaste"}}
	}

	for i, args := range append(images, texts...) {
		data, err := clipboardBytes(ctx, args)
		if ctx.Err() != nil {
			return ClipboardResult{Err: ctx.Err()}
		}

		if len(data) > imageLimit {
			return ClipboardResult{Err: errors.New("clipboard item exceeds 8 MiB")}
		}

		if err != nil || len(data) == 0 {
			continue
		}

		if i >= len(images) {
			if utf8.Valid(data) && bytes.IndexByte(data, 0) < 0 {
				return ClipboardResult{Text: string(data)}
			}

			continue
		}

		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || (format != "png" && format != "jpeg") || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 40_000_000 {
			return ClipboardResult{Err: errors.New("invalid or oversized screenshot (PNG or JPEG, max 40 MP)")}
		}

		return ClipboardResult{Image: "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(data)}
	}

	return ClipboardResult{Err: errors.New("no text or screenshot available")}
}

func clipboardCommand(ctx context.Context, args []string) *exec.Cmd {
	cmdEnv := []string{}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }

	for _, k := range []string{"PATH", "HOME", "DISPLAY", "WAYLAND_DISPLAY", "XDG_RUNTIME_DIR", "XAUTHORITY", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			cmdEnv = append(cmdEnv, k+"="+v)
		}
	}

	// macOS pasteboard tools choose their text encoding from the locale.
	if args[0] == "pbcopy" || args[0] == "pbpaste" {
		cmdEnv = append(cmdEnv, "LANG=en_US.UTF-8", "LC_ALL=en_US.UTF-8")
	}

	cmd.Env = cmdEnv

	return cmd
}

func x11Clipboard() bool { return os.Getenv("DISPLAY") != "" && os.Getenv("WAYLAND_DISPLAY") == "" }

// Probe wl-copy even without WAYLAND_DISPLAY: Box may provide a wrapper.
func WriteClipboard(parent context.Context, text string) error {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()

	writers := [][]string{{"wl-copy", "--type", "text/plain;charset=utf-8"}, {"xclip", "-selection", "clipboard", "-in"}, {"xsel", "--clipboard", "--input"}, {"termux-clipboard-set"}, {"clip.exe"}}
	if x11Clipboard() {
		writers[0], writers[1], writers[2] = writers[1], writers[2], writers[0]
	}

	if runtime.GOOS == "darwin" {
		writers = [][]string{{"pbcopy"}}
	}

	for _, args := range writers {
		cmd := clipboardCommand(ctx, args)

		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err == nil {
			return nil
		}

		if ctx.Err() != nil {
			break
		}
	}

	return errors.New("no working clipboard writer")
}

func clipboardBytes(ctx context.Context, args []string) ([]byte, error) {
	cmd := clipboardCommand(ctx, args)

	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	data, err := io.ReadAll(io.LimitReader(out, imageLimit+1))
	if err != nil || len(data) > imageLimit {
		_ = cmd.Cancel()
	}

	return data, errors.Join(err, cmd.Wait())
}
