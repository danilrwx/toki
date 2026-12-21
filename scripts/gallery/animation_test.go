// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package gallery

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"testing"
)

func demoPalette(background color.RGBA, colors ...color.RGBA) color.Palette {

	// Include each terminal color and shades for antialiased glyph edges.
	palette := color.Palette{background}
	const shades = 16
	for _, ink := range colors {
		for step := 1; step <= shades; step++ {
			blend := func(bg, fg uint8) uint8 {
				return uint8((int(bg)*(shades-step) + int(fg)*step) / shades)
			}
			palette = append(palette, color.RGBA{
				R: blend(background.R, ink.R), G: blend(background.G, ink.G), B: blend(background.B, ink.B), A: 255,
			})
		}
	}

	return palette
}

func renderAnimation(t *testing.T, frames map[string]frame) ([]byte, []byte) {
	t.Helper()
	palette := demoPalette(background, cream, gold, green, red, violet, mint, muted, blue)
	var animation gif.GIF // LoopCount zero makes the animation repeat.
	// Use the finished repair as the poster when animation is disabled.
	for _, shot := range []struct {
		name  string
		delay int // Hundredths of a second.
	}{{"chat", 280}, {"typing", 30}, {"typing-more", 30}, {"draft", 95}, {"reply", 320}, {"inspect", 170}} {
		frame := paintFrame(t, frames[shot.name])
		if len(animation.Image) > 0 && frame.Bounds() != animation.Image[0].Bounds() {
			t.Fatalf("animation frame %s has different dimensions", shot.name)
		}

		indexed := image.NewPaletted(frame.Bounds(), palette)
		draw.Draw(indexed, indexed.Bounds(), frame, image.Point{}, draw.Src)
		animation.Image = append(animation.Image, indexed)
		animation.Delay = append(animation.Delay, shot.delay)
	}

	encode := func() []byte {
		var out bytes.Buffer
		if err := gif.EncodeAll(&out, &animation); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	dark := encode()
	// Keep glyphs and timing identical. Only swap the indexed ink and paper colors.
	light := demoPalette(color.RGBA{251, 246, 237, 255},
		color.RGBA{40, 36, 37, 255}, color.RGBA{157, 55, 26, 255}, color.RGBA{44, 101, 64, 255},
		color.RGBA{173, 39, 28, 255}, color.RGBA{103, 68, 124, 255}, color.RGBA{26, 99, 101, 255}, color.RGBA{106, 96, 87, 255}, color.RGBA{37, 87, 154, 255})
	for _, frame := range animation.Image {
		frame.Palette = light
	}
	return dark, encode()
}
