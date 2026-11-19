package main

// Red-first tests for the 2026-10-14 /api/status instant-first-load fix
// (Mission 800): a cold shared snapshot cache (the common case right after
// a `commandem web` restart) made handleStatus block on the full
// snapshot.FetchFresh fan-out -- measured ~25s on the owner's real
// registry (see internal/snapshot's FetchFresh timing / CLAUDE.md's "How
// commandem status works") -- so a phone/PWA client's first load sat
// spinning the whole time. handleStatus now serves whatever snapshot was
// last PERSISTED (any age) immediately, honestly marked
// stale/stale_seconds/generated_at, and warms the cache in the background.
//
// Revert handleStatus to a bare `snapshot.Fetch` call (the pre-fix body) to
// see TestWebStatusServesPersistedSnapshotInstantlyOnColdCache and
// TestWebStatusBackgroundRefreshWarmsCacheForNextCall go red (no `stale`
// field / the ghost project never appears at all, since a bare Fetch on an
// empty cache runs FetchFresh synchronously and returns the LIVE registry
// immediately -- it would never surface the persisted ghost data this test
// asserts on). TestWebStatusNoStaleFieldWithNothingPersisted describes
// behavior that must hold in BOTH the old and new code (no persisted
// snapshot -> no stale emission), so it also guards against a future
// regression there.

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

// TestWebStatusServesPersistedSnapshotInstantlyOnColdCache: with a snapshot
// persisted from a prior fetch (and the live registry seeded separately),
// a cold-cache /api/status call returns the PERSISTED (stale) data, marked
// stale:true with a positive stale_seconds and a generated_at matching the
// backdated timestamp -- never the live registry synchronously re-fetched
// inline.
func TestWebStatusServesPersistedSnapshotInstantlyOnColdCache(t *testing.T) {
	setupStreamFixture(t) // registers "demo" under a fresh temp HOME
	writeBackdatedCacheEntry(t, []project.Project{{Name: "ghost-from-last-session", WorkingDir: "/tmp/ghost"}})

	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/status", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}

	var resp webStatusResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v\n%s", err, w.Body.String())
	}
	if !resp.Stale {
		t.Fatalf("expected stale:true on a cold-cache response, got %+v", resp)
	}
	if resp.StaleSeconds <= 0 {
		t.Fatalf("expected a positive stale_seconds, got %d", resp.StaleSeconds)
	}
	genAt, err := time.Parse(time.RFC3339, resp.GeneratedAt)
	if err != nil {
		t.Fatalf("generated_at %q did not parse: %v", resp.GeneratedAt, err)
	}
	if age := time.Since(genAt); age < 30*time.Minute {
		t.Fatalf("generated_at %v looks live, not the ~1h-old backdated entry (age %v)", genAt, age)
	}

	all := append(append(append([]webProjectJSON{}, resp.Attention...), resp.Active...), resp.Idle...)
	var sawGhost, sawLiveDemo bool
	for _, p := range all {
		if p.Name == "ghost-from-last-session" {
			sawGhost = true
		}
		if p.Name == "demo" {
			sawLiveDemo = true
		}
	}
	if !sawGhost {
		t.Fatalf("stale response did not carry the PERSISTED project: %+v", resp)
	}
	if sawLiveDemo {
		t.Fatalf("stale response leaked the live registry instead of serving the persisted one: %+v", resp)
	}
}

// TestWebStatusBackgroundRefreshWarmsCacheForNextCall proves the "revalidate"
// half: the cold-cache call above kicks a background snapshot.FetchFresh, so
// a SUBSEQUENT call -- once that refresh lands -- returns the LIVE registry
// with no stale field at all.
func TestWebStatusBackgroundRefreshWarmsCacheForNextCall(t *testing.T) {
	setupStreamFixture(t)
	writeBackdatedCacheEntry(t, []project.Project{{Name: "ghost-from-last-session", WorkingDir: "/tmp/ghost"}})

	s := newTestWebServer(t)
	if w := webReq(t, s, http.MethodGet, "/api/status", "test-web-token", ""); w.Code != http.StatusOK {
		t.Fatalf("first call status = %d: %s", w.Code, w.Body.String())
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		w := webReq(t, s, http.MethodGet, "/api/status", "test-web-token", "")
		var resp webStatusResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v\n%s", err, w.Body.String())
		}
		if !resp.Stale {
			all := append(append(append([]webProjectJSON{}, resp.Attention...), resp.Active...), resp.Idle...)
			var sawLiveDemo bool
			for _, p := range all {
				if p.Name == "demo" {
					sawLiveDemo = true
				}
			}
			if !sawLiveDemo {
				t.Fatalf("fresh response missing the live registered project: %+v", resp)
			}
			return // background refresh landed; fresh data confirmed
		}
		if time.Now().After(deadline) {
			t.Fatalf("background refresh never landed within %s", 5*time.Second)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestWebStatusNoStaleFieldWithNothingPersisted: with no snapshot EVER
// persisted (a brand-new support dir), /api/status falls back to the
// ordinary synchronous fetch directly -- no stale emission, matching
// today's behavior byte-for-byte. Holds whether or not the stale-first-load
// feature exists, guarding the "missing file" branch against regression.
func TestWebStatusNoStaleFieldWithNothingPersisted(t *testing.T) {
	setupStreamFixture(t)
	// No cache.Write / backdated entry: snapshot-cache.json does not exist.

	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/status", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var resp webStatusResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v\n%s", err, w.Body.String())
	}
	if resp.Stale {
		t.Fatalf("expected no stale emission with nothing persisted, got %+v", resp)
	}
}
