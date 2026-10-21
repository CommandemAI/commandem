package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/contract"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

// canonicalTempDir resolves t.TempDir() through any symlink in its path
// (on macOS, /var -> /private/var) before any test here uses it as a
// chatarchivepolicy/chatarchivehost PolicyParent/StateParent: both require
// filepath.EvalSymlinks(path) == path, exactly like
// internal/chatarchivehost's own test fixture already does for the same
// reason.
func canonicalTempDir(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// webArchiveFixture builds a real host for GET /api/session/archive: the
// registry project, a Claude account profile, an on-disk transcript, and a
// policy grant naming the static test-web-token as its principal -- the
// same shape internal/chatarchiveoperation's own tests use, since this
// test's job is the HTTP adapter's wiring, not a re-proof of the library
// chain underneath it (already covered there and in internal/chatarchivehost).
type webArchiveFixture struct {
	home, work, profile string
}

func newWebArchiveFixture(t *testing.T, home string) *webArchiveFixture {
	t.Helper()
	f := &webArchiveFixture{home: home, work: filepath.Join(home, "project"), profile: filepath.Join(home, "profile")}
	policyParent := filepath.Join(home, "chat-archive-policy")
	stateParent := filepath.Join(home, "chat-archive-state")
	for _, p := range []string{f.work, f.profile, policyParent, stateParent, filepath.Join(home, "projects"), filepath.Join(home, "agent-accounts", "claude")} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "projects", "fixture.toml"), []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", f.work)), 0600); err != nil {
		t.Fatal(err)
	}
	accountsRaw, _ := json.Marshal(map[string]any{"profiles": []any{map[string]any{"name": "Work", "home": f.profile}}})
	if err := os.WriteFile(filepath.Join(home, "agent-accounts", "claude", "accounts.json"), accountsRaw, 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.profile, "projects", claudesrc.EncodePath(f.work))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	for _, n := range []string{"first", "second", "third"} {
		line, _ := json.Marshal(map[string]any{"type": "user", "cwd": f.work, "sessionId": "session-a", "message": map[string]any{"role": "user", "content": "A-" + n}})
		raw = append(raw, append(line, '\n')...)
	}
	if err := os.WriteFile(filepath.Join(dir, "session-a.jsonl"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	principal := sha256.Sum256([]byte("test-web-token"))
	now := time.Now().UTC()
	document := map[string]any{"schema_version": 1, "revision": "revision-one", "grants": []any{map[string]any{
		"id": "grant-one", "purpose": "commandem.standard-archive-browse.v1",
		"principal_sha256": hex.EncodeToString(principal[:]), "project": "Fixture",
		"working_dir": f.work, "provider": "claude", "profile": "Work", "profile_home": f.profile,
		"session_id": "session-a", "not_before": now.Add(-time.Hour).Format(time.RFC3339Nano),
		"expires_at": now.Add(time.Hour).Format(time.RFC3339Nano), "revoked": false,
	}}}
	raw, _ = json.Marshal(document)
	if err := os.WriteFile(filepath.Join(policyParent, "archive-browse-policy.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return f
}

func archiveQuery(extra url.Values) string {
	q := url.Values{"project": {"Fixture"}, "profile": {"work"}, "session_id": {"session-a"}, "grant_id": {"grant-one"}}
	for k, vs := range extra {
		q[k] = vs
	}
	return "/api/session/archive?" + q.Encode()
}

func TestHandleSessionArchiveDeliversRealGrant(t *testing.T) {
	home := canonicalTempDir(t)
	t.Setenv("COMMANDEM_HOME", home)
	newWebArchiveFixture(t, home)
	s := newTestWebServer(t)

	w := webReq(t, s, http.MethodGet, archiveQuery(url.Values{"limit": {"1"}}), "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var page contract.ChatArchivePage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.State != "page" || len(page.Messages) != 1 || page.Messages[0].Text != "A-third" || page.OlderCursor == "" {
		t.Fatalf("unexpected page: %+v", page)
	}

	// Continuation with the real older_cursor must deliver the next row.
	next := webReq(t, s, http.MethodGet, archiveQuery(url.Values{"limit": {"1"}, "cursor": {page.OlderCursor}}), "test-web-token", "")
	if next.Code != http.StatusOK {
		t.Fatalf("continuation status = %d: %s", next.Code, next.Body.String())
	}
	var nextPage contract.ChatArchivePage
	if err := json.Unmarshal(next.Body.Bytes(), &nextPage); err != nil {
		t.Fatal(err)
	}
	if len(nextPage.Messages) != 1 || nextPage.Messages[0].Text != "A-second" {
		t.Fatalf("unexpected continuation page: %+v", nextPage)
	}
}

func TestHandleSessionArchiveUnconfiguredHostIsBlocked(t *testing.T) {
	home := canonicalTempDir(t)
	t.Setenv("COMMANDEM_HOME", home)
	// No chat-archive-policy / chat-archive-state directories created at all.
	s := newTestWebServer(t)

	w := webReq(t, s, http.MethodGet, archiveQuery(nil), "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var page contract.ChatArchivePage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.State != "blocked" || page.ReasonCode != "host_unavailable" || len(page.Messages) != 0 {
		t.Fatalf("unexpected unconfigured-host response: %+v", page)
	}
}

func TestHandleSessionArchiveMissingParamsAre400(t *testing.T) {
	home := canonicalTempDir(t)
	t.Setenv("COMMANDEM_HOME", home)
	newWebArchiveFixture(t, home)
	s := newTestWebServer(t)

	for name, drop := range map[string]string{"no_project": "project", "no_profile": "profile", "no_session": "session_id", "no_grant": "grant_id"} {
		t.Run(name, func(t *testing.T) {
			q := url.Values{"project": {"Fixture"}, "profile": {"work"}, "session_id": {"session-a"}, "grant_id": {"grant-one"}}
			q.Del(drop)
			w := webReq(t, s, http.MethodGet, "/api/session/archive?"+q.Encode(), "test-web-token", "")
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
			}
		})
	}
	t.Run("bad_limit", func(t *testing.T) {
		w := webReq(t, s, http.MethodGet, archiveQuery(url.Values{"limit": {"not-a-number"}}), "test-web-token", "")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
		}
	})
}

func TestHandleSessionArchiveOtherSessionIsBlockedNotLeaked(t *testing.T) {
	home := canonicalTempDir(t)
	t.Setenv("COMMANDEM_HOME", home)
	newWebArchiveFixture(t, home)
	s := newTestWebServer(t)

	// grant-one names session-a only; asking for session-b must refuse
	// categorically, the same "blocked"/"host_unavailable" shape as any
	// other refusal -- never a distinct status that would tell an
	// unauthorized caller WHY (session exists vs grant mismatch vs absent
	// project).
	w := webReq(t, s, http.MethodGet, archiveQuery(url.Values{"session_id": {"session-b"}}), "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var page contract.ChatArchivePage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.State != "blocked" || len(page.Messages) != 0 {
		t.Fatalf("unexpected cross-session response: %+v", page)
	}
}

func TestHandleSessionArchiveRequiresAuthentication(t *testing.T) {
	home := canonicalTempDir(t)
	t.Setenv("COMMANDEM_HOME", home)
	newWebArchiveFixture(t, home)
	s := newTestWebServer(t)

	w := webReq(t, s, http.MethodGet, archiveQuery(nil), "", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", w.Code, w.Body.String())
	}
	w = webReq(t, s, http.MethodGet, archiveQuery(nil), "wrong-token", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", w.Code, w.Body.String())
	}
}
