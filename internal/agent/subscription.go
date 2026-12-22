// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/danilrwx/toki/internal/auth"
)

// Only the Codex OAuth grant supports the ChatGPT usage endpoint. Direct
// OpenAI credentials are scoped to api.openai.com, even for the same user.
func (m Model) SubscriptionReader(p auth.Profile) func(context.Context) (Limits, error) {
	if !m.provider().codex() || !m.Responses || !p.ChatGPT || p.Base != auth.Codex || p.Name == "" || p.Name != m.Provider {
		return nil
	}

	return func(ctx context.Context) (Limits, error) {
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()

		return codexUsage(ctx, p, p.Transport)
	}
}

func codexUsage(ctx context.Context, source tokenSource, tr http.RoundTripper) (Limits, error) {
	var limits Limits

	login := errors.New("cannot read subscription limits · sign in again with /login")

	token, err := source.Token(ctx)
	if err != nil || token == "" {
		return limits, login
	}

	account, err := auth.CodexAccountID(token)
	if err != nil {
		return limits, login
	}

	client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://chatgpt.com/backend-api/wham/usage", nil)
		if err != nil {
			return limits, err
		}

		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("ChatGPT-Account-Id", account)
		req.Header.Set("Accept", "application/json")

		res, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return limits, ctx.Err()
			}

			return limits, errors.New("cannot reach the subscription service")
		}

		if res.StatusCode == http.StatusOK {
			defer func() { _ = res.Body.Close() }()
			return decodeCodexUsage(res.Body)
		}

		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			return limits, fmt.Errorf("subscription check failed · HTTP %d", res.StatusCode)
		}

		refresh, ok := source.(rejectedTokenRefresher)
		if attempt != 0 || !ok {
			return limits, login
		}

		token, err = refresh.RefreshRejected(ctx, token)
		if err != nil {
			return limits, login
		}

		if next, err := auth.CodexAccountID(token); err != nil || next != account {
			return limits, login
		}
	}

	return limits, login
}

func decodeCodexUsage(body io.Reader) (Limits, error) {
	type window struct {
		Used    *float64 `json:"used_percent"`
		Seconds int      `json:"limit_window_seconds"`
		Reset   int64    `json:"reset_at"`
	}

	var (
		payload struct {
			Quota struct {
				Primary   window `json:"primary_window"`
				Secondary window `json:"secondary_window"`
			} `json:"rate_limit"`
		}
		limits Limits
	)

	const maxSize = 1 << 20

	raw, err := io.ReadAll(io.LimitReader(body, maxSize+1))
	if err != nil || len(raw) > maxSize || json.Unmarshal(raw, &payload) != nil {
		return limits, errors.New("invalid subscription response")
	}

	for _, w := range []window{payload.Quota.Primary, payload.Quota.Secondary} {
		if w.Used != nil && w.Seconds%60 == 0 {
			limits.Observe(w.Seconds/60, *w.Used, w.Reset)
		}
	}

	return limits, nil
}
