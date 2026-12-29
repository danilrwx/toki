// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"sync"

	"github.com/danilrwx/toki/internal/mcp"
	"golang.org/x/image/draw"
)

const imageTokenEstimate = 1200

// IDs count user attachments in journal order, not messages in a projection.
// A tool result is never a new user attachment, even when it recalls one.
type screenshot struct {
	url      string
	index    int
	archived bool
}

func (s *Session) screenshots() []screenshot {
	var shots []screenshot

	for i, m := range s.Messages {
		if m.Role != "user" {
			continue
		}

		for _, url := range m.Images {
			shots = append(shots, screenshot{url, i, i < s.summaryEnd()})
		}
	}

	if len(shots) == 0 || len(s.Archived) == 0 {
		return shots
	}

	hidden := make(map[int]bool, len(s.Archived))
	for _, e := range s.Archived {
		hidden[e.Index] = true
	}

	for i, shot := range shots {
		shots[i].archived = shot.archived || hidden[shot.index]
	}

	return shots
}

type ScreenshotInfo struct {
	ID, Width, Height, SendWidth, SendHeight int
	Archived                                 bool
}

func (a *Agent) Screenshots() []ScreenshotInfo {
	var list []ScreenshotInfo

	for i, shot := range a.session.screenshots() {
		w, h := screenshotSize(shot.url)
		dw, dh := a.contextPolicy.imageSize(w, h)
		list = append(list, ScreenshotInfo{i + 1, w, h, dw, dh, shot.archived})
	}

	return list
}

func (a *Agent) Screenshot(id int) (string, bool) {
	shots := a.session.screenshots()
	if id < 1 || id > len(shots) {
		return "", false
	}

	return shots[id-1].url, true
}

func screenshotSize(url string) (int, int) {
	prefix, encoded, ok := strings.Cut(url, ",")
	if !ok || (prefix != "data:image/png;base64" && prefix != "data:image/jpeg;base64") {
		return 0, 0
	}

	cfg, format, err := image.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	if err != nil || prefix != "data:image/"+format+";base64" || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 40_000_000/cfg.Height {
		return 0, 0
	}

	return cfg.Width, cfg.Height
}

func (p ContextPolicy) imageSize(w, h int) (int, int) {
	if p.ImageResolution == "original" || w <= 0 || h <= 0 {
		return w, h
	}

	maxW, maxH := 1920, 1080
	if h > w {
		maxW, maxH = maxH, maxW
	}

	if w <= maxW && h <= maxH {
		return w, h
	}

	if int64(w)*int64(maxH) > int64(h)*int64(maxW) {
		return maxW, max(1, h*maxW/w)
	}

	return max(1, w*maxH/h), maxH
}

const screenshotBudget = 9 << 19 // 4.5 MiB of Base64, excluding the data URL header.

// Only optimize request copies. Never fetch external URLs.
func scaleScreenshot(url string, budget int) (string, error) {
	w, h := screenshotSize(url)
	prefix, encoded, _ := strings.Cut(url, ",")

	dw, dh := (ContextPolicy{}).imageSize(w, h)
	if w == dw && h == dh && len(encoded) <= budget {
		return url, nil
	}

	if w == 0 || len(encoded) > base64.StdEncoding.EncodedLen(8<<20) {
		return "", fmt.Errorf("cannot optimize screenshot: expected a PNG or JPEG up to 8 MiB and 40 megapixels")
	}

	src, _, err := image.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	if err != nil {
		return "", fmt.Errorf("decode screenshot: %w", err)
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)

	var lossless, photo bytes.Buffer
	if prefix == "data:image/png;base64" {
		if err := png.Encode(&lossless, dst); err != nil {
			return "", err
		}
	}
	// Flat colors and terminal text usually compress well as PNG. Only try
	// JPEG for dense opaque PNGs or when the lossless copy exceeds the limit.
	data := lossless.Bytes()

	over := base64.StdEncoding.EncodedLen(len(data)) > budget
	if len(data) == 0 || dst.Opaque() && (over || len(data) > dw*dh) {
		if err := jpeg.Encode(&photo, dst, &jpeg.Options{Quality: 90}); err != nil {
			return "", err
		}

		if len(data) == 0 || over || photo.Len()*4 < len(data)*3 {
			prefix = "data:image/jpeg;base64"
			data = photo.Bytes()
		}
	}

	if base64.StdEncoding.EncodedLen(len(data)) > budget {
		return "", fmt.Errorf("screenshot exceeds the %d-byte Base64 limit after resizing. Crop the image or select /settings image_resolution original", budget)
	}

	return prefix + "," + base64.StdEncoding.EncodeToString(data), nil
}

// Side questions share the agent but not the request slice. Only retain
// scaled copies for this agent, within a fixed memory budget.
type screenshotCache struct {
	mu     sync.Mutex
	scaled map[string]string
	size   int
}

func (c *screenshotCache) scaledURL(url string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if value, ok := c.scaled[url]; ok {
		return value, nil
	}

	value, err := scaleScreenshot(url, screenshotBudget)
	if err != nil || value == url {
		return value, err
	}

	if c.scaled == nil || c.size+len(url)+len(value) > 32<<20 {
		c.scaled = make(map[string]string)
		c.size = 0
	}

	c.scaled[url] = value
	c.size += len(url) + len(value)

	return value, nil
}

func (a *Agent) requestImages(ctx context.Context, history []message) ([]message, error) {
	if a.contextPolicy.ImageResolution == "original" {
		return history, nil
	}

	var out []message

	for i, m := range history {
		if m.Role != "user" && m.ImageRef == 0 {
			continue
		}

		copied := false

		for j, url := range m.Images {
			if err := ctx.Err(); err != nil {
				return nil, err
			}

			scaled, err := a.shots.scaledURL(url)
			if err != nil {
				return nil, err
			}

			if scaled == url {
				continue
			}

			if out == nil {
				out = slices.Clone(history)
			}

			if !copied {
				out[i].Images = slices.Clone(m.Images)
				copied = true
			}

			out[i].Images[j] = scaled
		}
	}

	if out == nil {
		out = history
	}

	return out, ctx.Err()
}

func (s *Session) hasArchivedScreenshots() bool {
	if s.Summary == nil && len(s.Archived) == 0 {
		return false
	}

	return slices.ContainsFunc(s.screenshots(), func(shot screenshot) bool { return shot.archived })
}

func recallImageDefinition() mcp.Definition {
	return mcp.Definition{Name: "recall_image", Description: "Read one archived user screenshot from this chat. Use its numeric ID only if the task needs the image.", Parameters: json.RawMessage(`{"type":"object","properties":{"id":{"type":"integer","minimum":1}},"required":["id"],"additionalProperties":false}`)}
}

func (s *Session) recallID(raw string) (int, error) {
	var (
		args map[string]json.RawMessage
		id   int
	)
	if json.Unmarshal([]byte(raw), &args) != nil || len(args) != 1 || json.Unmarshal(args["id"], &id) != nil || id < 1 {
		return 0, fmt.Errorf("%w: use one positive integer screenshot ID", errRemote)
	}

	shots := s.screenshots()
	if id > len(shots) || !shots[id-1].archived {
		return 0, fmt.Errorf("%w: screenshot is not archived in this chat", errRemote)
	}

	for _, m := range s.projection() {
		if m.ImageRef == id {
			return 0, fmt.Errorf("%w: screenshot already in context", errRemote)
		}
	}

	return id, nil
}
