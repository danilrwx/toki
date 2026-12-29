// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package terminal

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

func TestLinuxClipboardImages(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(1, 0, color.RGBA{R: 255, A: 255})

	for _, format := range []string{"webp", "bmp", "tiff", "png", "jpeg"} {
		t.Run(format, func(t *testing.T) {
			var (
				data bytes.Buffer
				err  error
			)

			switch format {
			case "webp":
				// Two red pixels, lossless WebP.
				_, err = data.ReadFrom(base64.NewDecoder(base64.StdEncoding, strings.NewReader("UklGRhwAAABXRUJQVlA4TA8AAAAvAQAAAAcQ/Y/+ByKi/wEA")))
			case "bmp":
				err = bmp.Encode(&data, img)
			case "tiff":
				err = tiff.Encode(&data, img, nil)
			case "png":
				err = png.Encode(&data, img)
			case "jpeg":
				err = jpeg.Encode(&data, img, nil)
			}

			if err != nil {
				t.Fatal(err)
			}

			dir := t.TempDir()
			t.Setenv("PATH", dir)
			t.Setenv("HOME", dir)
			t.Setenv("DISPLAY", "")
			t.Setenv("WAYLAND_DISPLAY", "")

			if err := os.WriteFile(filepath.Join(dir, "shot"), data.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}

			for _, tool := range []string{"wl-paste", "xclip"} {
				list, read := "--list-types", "--no-newline --type image/"
				if tool == "xclip" {
					read = "-selection clipboard -out -target image/"
					list = "-selection clipboard -out -target TARGETS"
				}

				script := `#!/bin/sh
printf '%s\n' "$*" >> "$HOME/calls"
case "$*" in
 "` + list + `") printf 'text/plain\nimage/` + format + `\n' ;;
 "` + read + format + `") exec /bin/cat "$HOME/shot" ;;
 *) exit 1 ;;
esac
`

				path := filepath.Join(dir, tool)
				if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
					t.Fatal(err)
				}

				got := ReadClipboard(t.Context())
				if got.Err != nil {
					t.Fatal(tool, got.Err)
				}

				if calls, err := os.ReadFile(filepath.Join(dir, "calls")); err != nil || string(calls) != list+"\n"+read+format+"\n" {
					t.Fatalf("unexpected %s calls %q: %v", tool, calls, err)
				}

				if err := os.Remove(filepath.Join(dir, "calls")); err != nil {
					t.Fatal(err)
				}

				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}

				if format == "png" || format == "jpeg" {
					if got.Image != "data:image/"+format+";base64,"+base64.StdEncoding.EncodeToString(data.Bytes()) {
						t.Fatal("native image changed")
					}

					continue
				}

				encoded, ok := strings.CutPrefix(got.Image, "data:image/png;base64,")

				decoded, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
				if !ok || err != nil || decoded.Bounds() != img.Bounds() || color.RGBAModel.Convert(decoded.At(0, 0)) != img.At(0, 0) {
					t.Fatal("invalid converted image", err)
				}
			}
		})
	}
}

func TestLinuxClipboardPriority(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)

	for _, tool := range []string{"wl-paste", "xclip"} {
		if err := os.WriteFile(filepath.Join(dir, tool), []byte("#!/bin/sh\necho 'image/tiff image/svg+xml image/bmp image/webp image/jpeg image/png'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	for _, x11 := range []bool{false, true} {
		var order []string
		for _, cmd := range clipboardImages(t.Context(), x11) {
			if len(order)%2 == 0 && (cmd[0] == "xclip") != x11 {
				t.Fatal("wrong backend order", cmd)
			}

			order = append(order, cmd[len(cmd)-1])
		}

		if strings.Join(order, " ") != "image/png image/png image/jpeg image/jpeg image/webp image/webp image/bmp image/bmp image/tiff image/tiff" {
			t.Fatal(order)
		}
	}
}

func TestClipboardConversionLimits(t *testing.T) {
	var b bytes.Buffer
	if err := bmp.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	// The header is valid but the pixel buffer is incomplete.
	data := b.Bytes()[:54]
	if got := clipboardImage(t.Context(), data); got.Err == nil || got.Image != "" {
		t.Fatal("accepted truncated bitmap")
	}

	binary.LittleEndian.PutUint32(data[18:], 10000)
	binary.LittleEndian.PutUint32(data[22:], 4001)

	if got := clipboardImage(t.Context(), data); got.Err == nil || !strings.Contains(got.Err.Error(), "40 MP") {
		t.Fatal("did not reject dimensions before decoding", got.Err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	out := clipboardPNG{ctx: ctx}
	if _, err := out.Write(make([]byte, imageLimit)); err != nil {
		t.Fatal(err)
	}

	if _, err := out.Write([]byte{0}); err == nil || out.buf.Len() != imageLimit {
		t.Fatal("accepted oversized output")
	}

	cancel()

	if _, err := out.Write(nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
