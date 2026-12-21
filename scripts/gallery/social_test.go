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
	"flag"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	scale "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

var social = flag.Bool("social", false, "generate GitHub social preview covers")

func TestSocialPreview(t *testing.T) {
	if !*social {
		t.Skip("run make social-preview to regenerate covers")
	}
	for _, variant := range []string{"ibis", "terminal"} {
		img := socialCover(t, variant)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if buf.Len() >= 1<<20 {
			t.Fatalf("%s cover is too large for GitHub: %d bytes", variant, buf.Len())
		}
		if err := os.WriteFile(filepath.Join("../../docs/assets", "social-"+variant+".png"), buf.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

type cover struct{ img *image.RGBA }

func (c cover) text(t *testing.T, x, y, size, limit int, style string, ink color.Color, value string) {
	t.Helper()
	f := face(t, style, size)
	if x+font.MeasureString(f, value).Ceil() > limit {
		t.Fatalf("social text does not fit: %s", value)
	}
	d := font.Drawer{Dst: c.img, Src: image.NewUniform(ink), Face: f, Dot: fixed.P(x, y)}
	d.DrawString(value)
}

func (c cover) rect(x, y, w, h int, ink color.Color) {
	draw.Draw(c.img, image.Rect(x, y, x+w, y+h), image.NewUniform(ink), image.Point{}, draw.Src)
}

func (c cover) path(ink color.Color, shape func(*vector.Rasterizer)) {
	r := vector.NewRasterizer(c.img.Bounds().Dx(), c.img.Bounds().Dy())
	shape(r)
	r.Draw(c.img, c.img.Bounds(), image.NewUniform(ink), image.Point{})
}

func (c cover) round(x, y, w, h, r float32, ink color.Color) {
	c.path(ink, func(p *vector.Rasterizer) {
		p.MoveTo(x+r, y)
		p.LineTo(x+w-r, y)
		p.QuadTo(x+w, y, x+w, y+r)
		p.LineTo(x+w, y+h-r)
		p.QuadTo(x+w, y+h, x+w-r, y+h)
		p.LineTo(x+r, y+h)
		p.QuadTo(x, y+h, x, y+h-r)
		p.LineTo(x, y+r)
		p.QuadTo(x, y, x+r, y)
		p.ClosePath()
	})
}

// Use the original illustration from the README, excluding the GIF's
// wordmark and one-pixel frame. Feather the edges into the cover background.
func (c cover) ibis(t *testing.T) {
	t.Helper()
	file, err := os.Open("../../docs/assets/toki-readme.gif")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	frame, err := gif.Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	if frame.Bounds().Size() != image.Pt(1080, 416) {
		t.Fatal("README GIF dimensions changed; check the illustration crop")
	}
	crop := image.Rect(422, 4, 1076, 411)
	const width = 748
	height := width * crop.Dy() / crop.Dx()
	art := image.NewRGBA(image.Rect(0, 0, width, height))
	scale.CatmullRom.Scale(art, art.Bounds(), frame, crop, draw.Src, nil)
	mask := image.NewAlpha(art.Bounds())
	for y := range height {
		for x := range width {
			opacity := min(1.0, float64(x)/106, float64(width-x-1)/60, float64(y)/32, float64(height-y-1)/25)
			mask.SetAlpha(x, y, color.Alpha{A: uint8(255 * opacity)})
		}
	}
	draw.DrawMask(c.img, art.Bounds().Add(image.Pt(532, (640-height)/2)), art, image.Point{}, mask, image.Point{}, draw.Over)
}

func socialCover(t *testing.T, variant string) *image.RGBA {
	const width, height = 1280, 640
	c := cover{image.NewRGBA(image.Rect(0, 0, width, height))}
	for y := range height {
		for x := range width {
			// Fade a cool light behind the illustration, not behind the wordmark.
			glow := max(0, 1-math.Hypot(float64(x-978)/640, float64(y-310)/500))
			c.img.SetRGBA(x, y, color.RGBA{12 + uint8(12*glow), 17 + uint8(23*glow), 24 + uint8(21*glow), 255})
		}
	}
	c.rect(66, 66, 1148, 1, color.RGBA{58, 70, 78, 255})
	c.rect(66, 573, 1148, 1, color.RGBA{58, 70, 78, 255})
	c.rect(66, 66, 46, 2, gold)
	c.text(t, 66, 126, 20, 600, "", green, "TERMINAL CODING AGENT")
	c.text(t, 59, 296, 145, 615, "-Bold", cream, "Toki")
	c.text(t, 67, 363, 33, 615, "", cream, "A coding agent that")
	c.text(t, 67, 410, 33, 615, "-Bold", gold, "respects your tokens.")
	c.text(t, 67, 618, 20, 680, "", muted, "github.com/danilrwx/toki")
	c.text(t, 1004, 618, 20, 1214, "", muted, "APACHE 2.0")
	if variant == "ibis" {
		c.ibis(t)
		return c.img
	}
	f, err := os.Open("../../docs/screenshots/terminal-chat.png")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	screenshot, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	c.round(635, 103, 578, 438, 18, color.RGBA{48, 63, 75, 255})
	c.round(636, 104, 576, 436, 17, background)
	c.text(t, 659, 141, 18, 1190, "", green, "tk · local demo")
	c.rect(659, 157, 529, 1, color.RGBA{48, 63, 75, 255})
	bounds := screenshot.Bounds()
	// Keep the pixels of a real Toki session, with its original aspect ratio.
	w := 514
	h := w * bounds.Dy() / bounds.Dx()
	if h > 351 {
		h = 351
		w = h * bounds.Dx() / bounds.Dy()
	}
	scale.CatmullRom.Scale(c.img, image.Rect(664, 167, 664+w, 167+h), screenshot, bounds, draw.Over, nil)
	return c.img
}
