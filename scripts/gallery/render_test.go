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
	red        = color.RGBA{240, 150, 151, 255}
	violet     = color.RGBA{198, 168, 231, 255}
	mint       = color.RGBA{148, 209, 179, 255}
	blue       = color.RGBA{128, 180, 236, 255}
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

func render(t *testing.T, pane frame) []byte {
	t.Helper()

	var buf bytes.Buffer
	if err := png.Encode(&buf, paintFrame(t, pane)); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

// Draw exactly the tmux grid. No titles, cropping, wallpaper or reflow.
func paintFrame(t *testing.T, pane frame) *image.RGBA {
	t.Helper()

	const cellW, cellH, padding = 14, 26, 16

	normal, strong := face(t, "", 22), face(t, "-Bold", 22)
	lines := strings.Split(strings.TrimSuffix(normalizeTimes(pane.raw), "\n"), "\n")
	if len(lines) < 2 {
		t.Fatal("empty capture")
	}

	img := image.NewRGBA(image.Rect(0, 0, pane.columns*cellW+2*padding, len(lines)*cellH+2*padding))
	fill := func(box image.Rectangle, ink color.RGBA) {
		draw.Draw(img, box, image.NewUniform(ink), image.Point{}, draw.Src)
	}
	fill(img.Bounds(), background)

	active, fg, dim := normal, cream, false

	for row, line := range lines {
		x, y := padding, padding+row*cellH

		for len(line) > 0 {
			chunk, rest, esc := strings.Cut(line, "\x1b[")
			for _, ch := range chunk {
				ink := fg
				if dim {
					ink = muted
				}

				d := font.Drawer{Dst: img, Src: image.NewUniform(ink), Face: active, Dot: fixed.P(x, y+20)}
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
					active, fg, dim = normal, cream, false
				case "1":
					active = strong
				case "2":
					dim = true
				case "31":
					fg = red
				case "32":
					fg = mint
				case "33":
					fg = gold
				case "34":
					fg = blue
				case "35":
					fg = violet
				case "36":
					fg = green
				case "90":
					fg = muted
				case "37", "39":
					fg = cream
				case "7":
					// Ignore the blinking editor cursor.
				default:
					t.Fatalf("unhandled SGR %q", code)
				}
			}
		}

		if x > img.Bounds().Dx()-padding {
			t.Fatal("line too wide")
		}
	}

	return img
}
