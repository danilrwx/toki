// Copyright 2026 Daniil Antoshin
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRefreshRejectedConcurrent(t *testing.T) {
	p := Profile{Name: "test", Base: OpenAI, ChatGPT: true, Dir: t.TempDir()}
	if err := p.locked(func(path string) error {
		return save(path, credential{Access: "old", Client: "client", Refresh: "refresh", Expires: time.Now().Add(time.Hour).Unix()})
	}); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)

		if r.FormValue("refresh_token") != "refresh" {
			t.Error("incorrect refresh token")
		}

		_, _ = fmt.Fprint(w, `{"access_token":"new","refresh_token":"new-refresh","scope":"chatgpt.tokens.use.direct","expires_in":3600}`)
	}))
	defer server.Close()

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			token, err := p.refresh(t.Context(), server.URL, "old")
			if err != nil || token != "new" {
				t.Errorf("refresh failed: %v", err)
			}
		})
	}

	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("got %d refreshes", calls.Load())
	}

	path, err := p.path()
	if err != nil {
		t.Fatal(err)
	}

	c, err := read(path)
	if err != nil || c.Refresh != "new-refresh" {
		t.Fatal("rotated credentials not saved", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := p.refresh(ctx, server.URL, "new"); err == nil {
		t.Fatal("cancelled refresh succeeded")
	}
}

func TestRefreshRejectedDoesNotChangeOtherProfiles(t *testing.T) {
	for _, p := range []Profile{{Base: OpenAI}, {ChatGPT: true, Base: "https://example.test"}} {
		if _, err := p.RefreshRejected(t.Context(), "old"); err == nil {
			t.Fatal("invalid profile refreshed")
		}
	}
}

func TestRefreshRejectedFailurePreservesCredentials(t *testing.T) {
	p := Profile{Name: "test", Base: OpenAI, ChatGPT: true, Dir: t.TempDir()}
	initial := credential{Access: "old", Client: "client", Refresh: "refresh", Expires: time.Now().Add(time.Hour).Unix()}

	if err := p.locked(func(path string) error { return save(path, initial) }); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "failure", http.StatusUnauthorized) }))
	defer server.Close()

	if _, err := p.refresh(t.Context(), server.URL, "old"); err == nil {
		t.Fatal("failed refresh succeeded")
	}

	path, err := p.path()
	if err != nil {
		t.Fatal(err)
	}

	current, err := read(path)
	if err != nil || current != initial {
		t.Fatal("failed refresh changed credentials", err)
	}
}
