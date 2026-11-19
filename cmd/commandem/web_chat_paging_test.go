package main

// Tests for the mobile-chat-timeout fix (phase mobile-session-timeout,
// 2026-10-13): /api/sessions and /api/session were timing out on the iOS
// TestFlight build over Tailscale because /api/session re-parsed + re-
// redacted a session's full transcript tail on EVERY request with no
// caching, and both endpoints had no protection against a retry storm
// under machine load. See web_chat.go's cachedWebSessionsFor /
// cachedWebSnapshotFor / pageWebChatMessages doc comments for the measured
// evidence and the fix's shape.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

func claudeLine(role, text string) string {
	b, _ := json.Marshal(map[string]any{
		"type":    role,
		"message": map[string]any{"role": role, "content": text},
	})
	return string(b)
}

func writeClaudeSessionFixtureLines(t *testing.T, claudeHome, workingDir, id string, lines []string) string {
	t.Helper()
	dir := filepath.Join(claudeHome, "projects", claude.EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func appendClaudeLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

// --- pageWebChatMessages: pure pagination logic ---

func TestPageWebChatMessagesDefaultReturnsNewestWindow(t *testing.T) {
	var all []webChatMessage
	for i := 0; i < 250; i++ {
		all = append(all, webChatMessage{Role: "user", Text: fmt.Sprintf("m%d", i)})
	}
	page, hasMore, nextBefore := pageWebChatMessages(all, nil, 200)
	if len(page) != 200 || page[0].Text != "m50" || page[199].Text != "m249" {
		t.Fatalf("page = %d first=%q last=%q", len(page), page[0].Text, page[199].Text)
	}
	if !hasMore || nextBefore == nil || *nextBefore != 50 {
		t.Fatalf("hasMore=%v nextBefore=%v, want true/50", hasMore, nextBefore)
	}
}

func TestPageWebChatMessagesBeforeCursorChainsToOlderPage(t *testing.T) {
	var all []webChatMessage
	for i := 0; i < 250; i++ {
		all = append(all, webChatMessage{Role: "user", Text: fmt.Sprintf("m%d", i)})
	}
	_, _, nextBefore := pageWebChatMessages(all, nil, 200)
	page2, hasMore2, nextBefore2 := pageWebChatMessages(all, nextBefore, 200)
	if len(page2) != 50 || page2[0].Text != "m0" || page2[len(page2)-1].Text != "m49" {
		t.Fatalf("older page = %d first=%q last=%q", len(page2), page2[0].Text, page2[len(page2)-1].Text)
	}
	if hasMore2 || nextBefore2 != nil {
		t.Fatalf("reached the oldest message but hasMore=%v nextBefore=%v", hasMore2, nextBefore2)
	}
}

func TestPageWebChatMessagesIndexStableAcrossAppend(t *testing.T) {
	// A `before` cursor handed out for a smaller transcript must still name
	// the same oldest-first boundary after more messages are appended --
	// the active-session case (claude's transcript grows every turn).
	var all []webChatMessage
	for i := 0; i < 250; i++ {
		all = append(all, webChatMessage{Role: "user", Text: fmt.Sprintf("m%d", i)})
	}
	_, _, nextBefore := pageWebChatMessages(all, nil, 200)
	grown := append(append([]webChatMessage{}, all...),
		webChatMessage{Role: "user", Text: "m250"}, webChatMessage{Role: "assistant", Text: "m251"})
	page, _, _ := pageWebChatMessages(grown, nextBefore, 200)
	if len(page) != 50 || page[0].Text != "m0" || page[len(page)-1].Text != "m49" {
		t.Fatalf("cursor drifted after append: %d messages, first=%q last=%q", len(page), page[0].Text, page[len(page)-1].Text)
	}
}

func TestPageWebChatMessagesShortTranscriptHasNoMore(t *testing.T) {
	var all []webChatMessage
	for i := 0; i < 5; i++ {
		all = append(all, webChatMessage{Role: "user", Text: fmt.Sprintf("m%d", i)})
	}
	page, hasMore, nextBefore := pageWebChatMessages(all, nil, webTranscriptRows)
	if len(page) != 5 || hasMore || nextBefore != nil {
		t.Fatalf("short transcript = %d hasMore=%v nextBefore=%v", len(page), hasMore, nextBefore)
	}
}

// --- parseWebSessionPaging: query-param validation ---

func TestParseWebSessionPagingDefaultsAndValidation(t *testing.T) {
	before, limit, err := parseWebSessionPaging(url.Values{})
	if err != nil || before != nil || limit != webTranscriptRows {
		t.Fatalf("defaults (old client, no params): before=%v limit=%d err=%v", before, limit, err)
	}
	before, limit, err = parseWebSessionPaging(url.Values{"before": {"42"}, "limit": {"10"}})
	if err != nil || before == nil || *before != 42 || limit != 10 {
		t.Fatalf("explicit params: before=%v limit=%d err=%v", before, limit, err)
	}
	if _, _, err := parseWebSessionPaging(url.Values{"limit": {"-1"}}); err == nil {
		t.Fatal("negative limit must be rejected")
	}
	if _, _, err := parseWebSessionPaging(url.Values{"before": {"nope"}}); err == nil {
		t.Fatal("non-numeric before must be rejected")
	}
	if _, _, err := parseWebSessionPaging(url.Values{"before": {"-1"}}); err == nil {
		t.Fatal("negative before must be rejected")
	}
	_, limit, err = parseWebSessionPaging(url.Values{"limit": {"999999"}})
	if err != nil || limit != webSessionPageMax {
		t.Fatalf("an oversized limit should clamp to webSessionPageMax, got %d err=%v", limit, err)
	}
}

// --- cachedWebSessionsFor: /api/sessions must not re-list on every call ---

func TestCachedWebSessionsForSkipsRepeatCallsWithinTTL(t *testing.T) {
	t.Cleanup(func() {
		webSessionsListCache.mu.Lock()
		webSessionsListCache.byKey = map[string]webSessionsListEntry{}
		webSessionsListCache.mu.Unlock()
		webNowFn = time.Now
	})
	claudeHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeHome)
	workingDir := t.TempDir()
	writeClaudeSessionFixtureLines(t, claudeHome, workingDir, "s1",
		[]string{claudeLine("user", "hello"), claudeLine("assistant", "hi")})

	fakeNow := time.Now()
	webNowFn = func() time.Time { return fakeNow }

	before := webSessionsListCalls.Load()
	if _, err := cachedWebSessionsFor("claude", workingDir); err != nil {
		t.Fatal(err)
	}
	if _, err := cachedWebSessionsFor("claude", workingDir); err != nil {
		t.Fatal(err)
	}
	if got := webSessionsListCalls.Load() - before; got != 1 {
		t.Fatalf("underlying listing invoked %d times for two calls within the TTL, want 1 (cache miss)", got)
	}

	fakeNow = fakeNow.Add(webSessionsListCacheTTL + time.Second)
	if _, err := cachedWebSessionsFor("claude", workingDir); err != nil {
		t.Fatal(err)
	}
	if got := webSessionsListCalls.Load() - before; got != 2 {
		t.Fatalf("underlying listing invoked %d times after TTL expiry, want 2 (one more miss)", got)
	}
}

// --- cachedWebSnapshotFor: /api/session must not re-parse an unchanged file ---

func TestCachedWebSnapshotForSkipsReparseUntilTranscriptChanges(t *testing.T) {
	claudeHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeHome)
	workingDir := t.TempDir()
	path := writeClaudeSessionFixtureLines(t, claudeHome, workingDir, "s1",
		[]string{claudeLine("user", "hello"), claudeLine("assistant", "hi")})

	revision, err := webSessionRevision("claude", workingDir, "s1")
	if err != nil {
		t.Fatal(err)
	}

	before := webSnapshotParses.Load()
	snap1, err := cachedWebSnapshotFor("claude", workingDir, "s1", revision)
	if err != nil {
		t.Fatal(err)
	}
	snap2, err := cachedWebSnapshotFor("claude", workingDir, "s1", revision)
	if err != nil {
		t.Fatal(err)
	}
	if got := webSnapshotParses.Load() - before; got != 1 {
		t.Fatalf("transcript parsed %d times for two requests against an unchanged file, want 1", got)
	}
	if len(snap1.Messages) != len(snap2.Messages) || len(snap1.Messages) != 2 {
		t.Fatalf("cached snapshot diverged or wrong length: %d vs %d", len(snap1.Messages), len(snap2.Messages))
	}

	// Append a turn (the active-session case: append-only, mtime+size change).
	time.Sleep(10 * time.Millisecond)
	appendClaudeLine(t, path, claudeLine("user", "more"))
	newRevision, err := webSessionRevision("claude", workingDir, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if newRevision == revision {
		t.Fatal("revision did not change after an append; the test fixture is not exercising a real change")
	}
	snap3, err := cachedWebSnapshotFor("claude", workingDir, "s1", newRevision)
	if err != nil {
		t.Fatal(err)
	}
	if got := webSnapshotParses.Load() - before; got != 2 {
		t.Fatalf("transcript not re-parsed after a real change: %d parses, want 2", got)
	}
	if len(snap3.Messages) != 3 {
		t.Fatalf("re-parsed snapshot = %d messages, want 3", len(snap3.Messages))
	}
}

// --- end-to-end over the real HTTP handler ---

func TestHandleSessionMessagesOldClientGetsBoundedResponseAndCanPageOlder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	claudeHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeHome)
	workingDir := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "PageProj", WorkingDir: workingDir}); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for i := 0; i < 250; i++ {
		lines = append(lines, claudeLine("user", fmt.Sprintf("turn-%d", i)))
	}
	writeClaudeSessionFixtureLines(t, claudeHome, workingDir, "sess-1", lines)

	s := newTestWebServer(t)

	// An old client sends neither `before` nor `limit`: it must still get a
	// single valid, BOUNDED response (never the whole 250-message file).
	w := webReq(t, s, "GET", "/api/session?project=PageProj&id=sess-1", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var resp webSessionMessagesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Messages) != webTranscriptRows {
		t.Fatalf("old client (no paging params) got %d messages, want the default bounded page of %d", len(resp.Messages), webTranscriptRows)
	}
	if !resp.HasMore || resp.NextBefore == nil {
		t.Fatalf("expected more history behind a cursor, got has_more=%v next_before=%v", resp.HasMore, resp.NextBefore)
	}
	if resp.Messages[0].Text != "turn-50" || resp.Messages[len(resp.Messages)-1].Text != "turn-249" {
		t.Fatalf("default window = %q..%q, want turn-50..turn-249", resp.Messages[0].Text, resp.Messages[len(resp.Messages)-1].Text)
	}

	// Scrolling up: before=<cursor> must return the chunk immediately
	// preceding it, and signal there is nothing older left.
	older := webReq(t, s, "GET",
		fmt.Sprintf("/api/session?project=PageProj&id=sess-1&before=%d", *resp.NextBefore),
		"test-web-token", "")
	if older.Code != http.StatusOK {
		t.Fatalf("older-page status = %d: %s", older.Code, older.Body.String())
	}
	var olderResp webSessionMessagesResponse
	if err := json.Unmarshal(older.Body.Bytes(), &olderResp); err != nil {
		t.Fatal(err)
	}
	if len(olderResp.Messages) != 50 || olderResp.Messages[0].Text != "turn-0" ||
		olderResp.Messages[len(olderResp.Messages)-1].Text != "turn-49" {
		t.Fatalf("older page = %d messages, first=%q last=%q",
			len(olderResp.Messages), olderResp.Messages[0].Text, olderResp.Messages[len(olderResp.Messages)-1].Text)
	}
	if olderResp.HasMore || olderResp.NextBefore != nil {
		t.Fatalf("reached the start of the transcript but has_more=%v next_before=%v", olderResp.HasMore, olderResp.NextBefore)
	}

	// The two pages must not overlap.
	if resp.Messages[0].Text == olderResp.Messages[len(olderResp.Messages)-1].Text {
		t.Fatal("paged windows overlap")
	}
}

func TestHandleSessionMessagesRejectsInvalidPagingParams(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	claudeHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeHome)
	workingDir := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "BadPageProj", WorkingDir: workingDir}); err != nil {
		t.Fatal(err)
	}
	writeClaudeSessionFixtureLines(t, claudeHome, workingDir, "sess-1",
		[]string{claudeLine("user", "hello"), claudeLine("assistant", "hi")})

	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/session?project=BadPageProj&id=sess-1&limit=not-a-number", "test-web-token", "")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit = %d, want 400: %s", w.Code, w.Body.String())
	}
}

func TestHandleSessionMessagesStillHonorsETagNotModified(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	claudeHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeHome)
	workingDir := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "EtagProj", WorkingDir: workingDir}); err != nil {
		t.Fatal(err)
	}
	writeClaudeSessionFixtureLines(t, claudeHome, workingDir, "sess-1",
		[]string{claudeLine("user", "hello"), claudeLine("assistant", "hi")})

	s := newTestWebServer(t)
	first := webReq(t, s, "GET", "/api/session?project=EtagProj&id=sess-1", "test-web-token", "")
	if first.Code != http.StatusOK {
		t.Fatalf("first status = %d", first.Code)
	}
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	r := httptest.NewRequest("GET", "/api/session?project=EtagProj&id=sess-1", nil)
	r.Header.Set("Authorization", "Bearer test-web-token")
	r.Header.Set("If-None-Match", etag)
	r.RemoteAddr = "127.0.0.1:50000"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusNotModified {
		t.Fatalf("conditional status = %d, want 304", w.Code)
	}
}
