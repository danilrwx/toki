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

package gallery

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var (
	background = color.RGBA{12, 17, 24, 255}
	cream      = color.RGBA{243, 221, 186, 255}
	gold       = color.RGBA{224, 177, 133, 255}
	green      = color.RGBA{156, 194, 140, 255}
	muted      = color.RGBA{167, 157, 134, 255}
)

func face(t *testing.T, style string, size int) font.Face {
	t.Helper()

	dir := os.Getenv("DEJAVU_DIR")
	if dir == "" {
		dir = "/usr/share/fonts/truetype/dejavu"
	}

	data, err := os.ReadFile(filepath.Join(dir, "DejaVuSansMono"+style+".ttf"))
	if err != nil {
		t.Fatal(err)
	}

	f, err := opentype.Parse(data)
	if err != nil {
		t.Fatal(err)
	}

	result, err := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = result.Close() })

	return result
}

type frame struct {
	raw     string
	columns int
}

// Draw exactly the tmux grid. No titles, cropping, wallpaper or reflow.
func render(t *testing.T, pane frame) []byte {
	t.Helper()

	const cellW, cellH, padding = 18, 36, 24

	normal, strong := face(t, "", 30), face(t, "-Bold", 30)
	raw := pane.raw
	raw = elapsed.ReplaceAllString(raw, "1s (↑")
	raw = age.ReplaceAllString(raw, "3s ago")
	raw = next.ReplaceAllString(raw, "next in 3m57s")
	raw = working.ReplaceAllString(raw, "Working (1s)")

	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	if len(lines) < 2 {
		t.Fatal("empty capture")
	}

	img := image.NewRGBA(image.Rect(0, 0, pane.columns*cellW+2*padding, len(lines)*cellH+2*padding))
	fill := func(box image.Rectangle, ink color.RGBA) {
		draw.Draw(img, box, image.NewUniform(ink), image.Point{}, draw.Src)
	}
	fill(img.Bounds(), background)

	active, fg, dim, inverse := normal, cream, false, false

	for row, line := range lines {
		x, y := padding, padding+row*cellH

		for len(line) > 0 {
			chunk, rest, esc := strings.Cut(line, "\x1b[")
			for _, ch := range chunk {
				ink := fg
				if dim {
					ink = muted
				}

				if inverse {
					fill(image.Rect(x, y, x+cellW, y+cellH), gold)

					ink = background
				}

				d := font.Drawer{Dst: img, Src: image.NewUniform(ink), Face: active, Dot: fixed.P(x, y+28)}
				d.DrawString(string(ch))

				x += cellW
			}

			if !esc {
				break
			}

			codes, tail, ok := strings.Cut(rest, "m")
			if !ok {
				t.Fatalf("unexpected escape: %q", rest)
			}

			line = tail

			for _, code := range strings.Split(codes, ";") {
				switch code {
				case "0":
					active, fg, dim, inverse = normal, cream, false, false
				case "1":
					active = strong
				case "2":
					dim = true
				case "36":
					fg = green
				case "39":
					fg = cream
				case "7":
					inverse = true
				default:
					t.Fatalf("unhandled SGR %q", code)
				}
			}
		}

		if x > img.Bounds().Dx()-padding {
			t.Fatal("line too wide")
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}
