// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

func screenshotFixture(t *testing.T, format string, w, h int) string {
	t.Helper()

	var buf bytes.Buffer

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if format == "jpeg" {
		if err := jpeg.Encode(&buf, img, nil); err != nil {
			t.Fatal(err)
		}
	} else if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	return "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestRequestImageResolution(t *testing.T) {
	a := persistedAgent(t, t.TempDir())
	original := screenshotFixture(t, "png", 2400, 120)
	portrait := screenshotFixture(t, "jpeg", 120, 2400)
	small := screenshotFixture(t, "png", 4, 4)
	source := []string{original, portrait, small}

	var sent []string

	a.backend = modelFunc(func(_ context.Context, req modelRequest) (completion, error) {
		for _, m := range req.history {
			if m.Content == "inspect" {
				sent = m.Images
			}
		}

		return completion{message: message{Role: "assistant", Content: "ok"}}, nil
	})
	if _, err := a.StreamTurn(t.Context(), Input{Text: "inspect", Images: source}, nil, nil); err != nil {
		t.Fatal(err)
	}

	if len(sent) != 3 || sent[2] != small || !strings.HasPrefix(sent[1], "data:image/jpeg;") {
		t.Fatal("wrong image order or format")
	}

	if w, h := screenshotSize(sent[0]); w != 1920 || h != 96 {
		t.Fatal(w, h)
	}

	if w, h := screenshotSize(sent[1]); w != 96 || h != 1920 {
		t.Fatal(w, h)
	}

	if w, h := (ContextPolicy{}).imageSize(3840, 2160); w != 1920 || h != 1080 {
		t.Fatal(w, h)
	}

	if stats := a.ContextStats(); stats.ImageTokens != 3600 || stats.Attachments != 3 {
		t.Fatal(stats)
	}

	shots := a.Screenshots()
	if len(shots) != 3 || shots[0].Width != 2400 || shots[0].SendWidth != 1920 || shots[1].Archived {
		t.Fatal(shots)
	}

	if url, ok := a.Screenshot(1); !ok || url != original || source[1] != portrait {
		t.Fatal("journal or input changed")
	}

	a.SetContextPolicy(ContextPolicy{ImageResolution: "original"})

	if _, err := a.Turn(t.Context(), "check"); err != nil || !slices.Equal(sent, source) {
		t.Fatal("originals missing", err)
	}

	if (ContextPolicy{ImageResolution: "other"}).Validate() == nil {
		t.Fatal("accepted unknown policy")
	}

	a.SetContextPolicy(ContextPolicy{})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := a.requestImages(ctx, a.context("")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestRecallScreenshot(t *testing.T) {
	home := t.TempDir()
	a := persistedAgent(t, home)
	first := screenshotFixture(t, "png", 2, 2)

	second := screenshotFixture(t, "png", 4, 3)
	if _, err := a.StreamTurn(t.Context(), Input{Text: "two", Images: []string{first, second}}, nil, nil); err != nil {
		t.Fatal(err)
	}

	for _, text := range []string{"later", "latest"} {
		if _, err := a.Turn(t.Context(), text); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := a.session.recallID(`{"id":2}`); err == nil {
		t.Fatal("active images are not eligible")
	}

	if n, err := a.Compact(true); err != nil || n <= 0 {
		t.Fatal(n, err)
	}

	for _, bad := range []string{`{"id":0}`, `{"id":3}`, `{"id":1,"path":"x"}`, `{"id":"2"}`} {
		if _, err := a.session.recallID(bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}

	calls := 0

	a.backend = modelFunc(func(_ context.Context, req modelRequest) (completion, error) {
		calls++
		if calls == 1 {
			offered := false
			for _, tool := range req.tools {
				offered = offered || tool.Name == "recall_image"
			}

			if !strings.Contains(req.history[3].Content, "Screenshot #2 · 4×3") {
				t.Fatal("missing screenshot ID and dimensions")
			}

			if !offered {
				t.Fatal("missing recall tool")
			}

			return completion{message: message{Role: "assistant", Calls: []call{invocationFor("shot", "recall_image", `{"id":2}`)}}}, nil
		}

		last := req.history[len(req.history)-1]
		if last.CallID != "shot" || !slices.Equal(last.Images, []string{second}) {
			t.Fatal("wrong tool result")
		}

		for _, m := range req.history[:len(req.history)-1] {
			if len(m.Images) > 0 {
				t.Fatal("other screenshot restored")
			}
		}

		return completion{message: message{Role: "assistant", Content: "ok"}}, nil
	})
	if _, err := a.Turn(t.Context(), "read screenshot 2"); err != nil || calls != 2 {
		t.Fatal(calls, err)
	}

	if _, err := a.session.recallID(`{"id":2}`); err == nil {
		t.Fatal("repeated active recall")
	}

	if stats := a.ContextStats(); stats.Attachments != 1 || stats.ArchivedImages != 2 || stats.Paused {
		t.Fatal(stats)
	}

	disk := Session{dir: a.session.dir}
	if err := disk.load(); err != nil {
		t.Fatal(err)
	}

	i := len(disk.Messages) - 2
	if disk.Messages[i].ImageRef != 2 || len(disk.Messages[i].Images) != 0 || !slices.Equal(disk.projection()[i].Images, []string{second}) {
		t.Fatal("image not replayed by reference")
	}

	if err := a.RestoreContext(); err != nil || a.ContextStats().Attachments != 2 {
		t.Fatal("full restore duplicated recalled image", err)
	}

	disk.Summary = &contextSummary{FirstKept: 5, Text: "before"}

	projected := disk.projection()
	if !strings.Contains(projected[1].Content, "IDs: 1 to 2") || !slices.Equal(projected[len(projected)-2].Images, []string{second}) {
		t.Fatal("summary lost reference")
	}

	if _, err := persistedAgent(t, t.TempDir()).session.recallID(`{"id":2}`); err == nil {
		t.Fatal("image crossed sessions")
	}
}

func TestScreenshotPayload(t *testing.T) {
	small := screenshotFixture(t, "jpeg", 15, 12)
	if got, err := scaleScreenshot(small, screenshotBudget); err != nil || got != small {
		t.Fatal("small JPEG changed", err)
	}

	img := image.NewRGBA(image.Rect(0, 0, 2400, 120))
	text := image.NewRGBA(image.Rect(0, 0, 1200, 60))
	draw.Draw(text, text.Bounds(), image.Black, image.Point{}, draw.Src)
	d := font.Drawer{Dst: text, Src: image.White, Face: basicfont.Face7x13, Dot: fixed.P(10, 30)}
	d.DrawString("$ go test ./...")
	draw.NearestNeighbor.Scale(img, img.Bounds(), text, text.Bounds(), draw.Src, nil)

	encode := func() string {
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}

		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	}

	img.SetRGBA(0, 0, color.RGBA{})

	original := encode()

	got, err := scaleScreenshot(original, screenshotBudget)
	if err != nil || !strings.HasPrefix(got, "data:image/png;base64,") {
		t.Fatal("lost PNG", err)
	}

	_, raw, _ := strings.Cut(got, ",")

	scaled, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(raw)))
	if err != nil {
		t.Fatal(err)
	}

	if _, _, _, a := scaled.At(0, 0).RGBA(); a == 65535 {
		t.Fatal("lost transparency")
	}

	bright := 0

	for y := 30; y < 52; y++ {
		for x := 15; x < 190; x++ {
			if r, _, _, _ := scaled.At(x, y).RGBA(); r > 50000 {
				bright++
			}
		}
	}

	if bright < 100 {
		t.Fatal("low text contrast", bright)
	}

	if _, err := scaleScreenshot(original, 128); err == nil || !strings.Contains(err.Error(), "Base64 limit") {
		t.Fatal("missing budget error", err)
	}
	// A dense opaque image benefits from lossy compression.
	var seed uint32 = 7
	for i := range img.Pix {
		seed = 1664525*seed + 1013904223

		img.Pix[i] = byte(seed >> 24)
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}

	original = encode()

	got, err = scaleScreenshot(original, screenshotBudget)
	if err != nil || !strings.HasPrefix(got, "data:image/jpeg;base64,") || len(got)*4 >= len(original)*3 || len(got) > screenshotBudget {
		t.Fatal("expected smaller JPEG", err)
	}
}
