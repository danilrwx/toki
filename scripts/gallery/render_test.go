package gallery

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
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

// Fade the artwork on the right of the GIF's first frame into the terminal.
func backdrop(t *testing.T, small bool) *image.RGBA {
	data, err := os.ReadFile("../../docs/toki-readme.gif")
	if err != nil {
		t.Fatal(err)
	}

	art, err := gif.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	const width, height = 1580, 850

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(background), image.Point{}, draw.Src)

	scale, alpha := 1.03, 0.62
	if small {
		scale, alpha = 0.73, 0.13
	}

	w, h := int(640*scale), int(416*scale)
	for y := range h {
		for x := range w {
			mix := min(1, float64(x)/(float64(w)*0.46)) * min(1, float64(y)/85) * alpha
			blend := func(v uint32, b uint8) uint8 { return uint8(float64(b)*(1-mix) + float64(v>>8)*mix + 0.5) }
			r, g, b, _ := art.At(440+int(float64(x)/scale), int(float64(y)/scale)).RGBA()
			img.SetRGBA(width-w+x, height-h+y, color.RGBA{blend(r, background.R), blend(g, background.G), blend(b, background.B), 255})
		}
	}

	return img
}

func render(t *testing.T, raw, title string, size int) []byte {
	t.Helper()
	img := backdrop(t, size == 23)
	text := func(x, y int, face font.Face, fg color.RGBA, s string) {
		d := font.Drawer{Dst: img, Src: image.NewUniform(fg), Face: face, Dot: fixed.P(x, y)}
		d.DrawString(s)
	}
	text(52, 63, face(t, "-Bold", 25), green, "tk")
	text(101, 63, face(t, "-Bold", 23), gold, "/  "+title)
	draw.Draw(img, image.Rect(53, 91, 1527, 93), image.NewUniform(color.RGBA{49, 65, 76, 255}), image.Point{}, draw.Src)

	normal, strong := face(t, "", size), face(t, "-Bold", size)
	raw = elapsed.ReplaceAllString(raw, "1s (↑")
	raw = age.ReplaceAllString(raw, "3s ago")
	raw = working.ReplaceAllString(raw, "Working (1s)")

	lines := strings.Split(strings.Trim(raw, "\n"), "\n")
	if len(lines) < 2 {
		t.Fatal("empty capture: " + title)
	}

	dy := min(41, 680/(len(lines)-1))
	y := 471 - (len(lines)-1)*dy/2
	active, fg, dim := normal, cream, false

	for _, line := range lines {
		x := 52

		for len(line) > 0 {
			chunk, rest, esc := strings.Cut(line, "\x1b[")
			for _, ch := range chunk {
				ink := fg
				if dim {
					ink = muted
				} else if ch == '┃' || ch == '•' {
					ink = gold
				}

				text(x, y, active, ink, string(ch))
				x += (size*6 + 5) / 10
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
				case "36":
					fg = green
				case "39":
					fg = cream
				case "7": // Ignore cursor blink.
				default:
					t.Fatalf("unhandled SGR %q", code)
				}
			}
		}

		if x > img.Bounds().Dx()-25 {
			t.Fatal("line too wide: " + title)
		}

		y += dy
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}
