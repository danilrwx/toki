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
		if err := os.WriteFile(filepath.Join("../../docs", "social-"+variant+".png"), buf.Bytes(), 0644); err != nil {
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

func (c cover) ibis() {
	// The ibis is a single silhouette with a warm beak and a shaded wing.
	c.path(gold, func(p *vector.Rasterizer) {
		p.MoveTo(951, 205)
		p.CubeTo(1025, 204, 1105, 235, 1140, 313)
		p.CubeTo(1083, 268, 1025, 250, 961, 238)
		p.ClosePath()
	})
	c.path(gold, func(p *vector.Rasterizer) {
		p.MoveTo(847, 446)
		p.LineTo(837, 501)
		p.LineTo(866, 501)
		p.LineTo(866, 509)
		p.LineTo(826, 509)
		p.LineTo(837, 443)
		p.ClosePath()
		p.MoveTo(881, 446)
		p.LineTo(900, 521)
		p.LineTo(926, 521)
		p.LineTo(926, 529)
		p.LineTo(893, 529)
		p.LineTo(873, 448)
		p.ClosePath()
	})
	c.path(cream, func(p *vector.Rasterizer) {
		p.MoveTo(725, 420)
		p.CubeTo(752, 381, 806, 354, 850, 355)
		p.CubeTo(903, 356, 914, 330, 907, 298)
		p.CubeTo(903, 274, 874, 255, 867, 231)
		p.CubeTo(856, 195, 882, 159, 922, 165)
		p.CubeTo(955, 171, 976, 191, 982, 220)
		p.CubeTo(962, 238, 927, 230, 920, 244)
		p.CubeTo(913, 257, 944, 276, 959, 301)
		p.CubeTo(1001, 372, 958, 447, 883, 461)
		p.CubeTo(833, 473, 763, 452, 725, 420)
		p.ClosePath()
	})
	c.path(color.RGBA{191, 165, 136, 255}, func(p *vector.Rasterizer) {
		p.MoveTo(755, 420)
		p.CubeTo(815, 359, 897, 378, 942, 358)
		p.CubeTo(933, 415, 877, 454, 811, 446)
		p.CubeTo(789, 443, 770, 433, 755, 420)
		p.ClosePath()
	})
	c.round(943, 198, 10, 10, 5, background)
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
		c.ibis()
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
