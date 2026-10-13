package main

// Red-first tests for the 2026-10-13 cold-start first-paint fix: a cold
// `commandem stream` connect ran the full source fan-out (measured 18-31s
// on a large registry; see CLAUDE.md's "How commandem status works" and
// the matching roadmap Mission) before emitting anything past `hello`, so
// a long-lived consumer (the menubar sidebar) sat blank the whole time.
// streamConnOptions now emits whatever snapshot was last PERSISTED to disk
// (any age) first, honestly marked stale, then the real fresh snapshot
// when the fan-out completes.
//
// Revert the streamConnOptions change (restore the pre-fix body) to see
// these go red: TestStreamEmitsStaleSnapshotFirstThenFresh and
// TestStreamCorruptPersistedSnapshotIsQuarantined would fail (no `stale`
// snapshot / no quarantine), while TestStreamStaleSnapshotNeverAttentionDiffs
// and TestStreamMissingPersistedSnapshotFallsBackToPriorBehavior describe
// behavior that must hold in BOTH the old and new code (they pin the
// contract so the fix can't regress it later).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
)

// chanWriter forwards each Write call (one NDJSON line per json.Encoder.
// Encode -- Encode always issues exactly one Write of the full encoded
// line including its trailing newline) onto a buffered channel, so a test
// can read exact lines in order without sleep-polling a shared buffer.
// Buffered generously so a write never blocks once the test stops reading
// (letting the producer goroutine run to completion after ctx is
// cancelled, instead of deadlocking on a full/unread channel).
type chanWriter struct {
	lines chan []byte
}

func newChanWriter() *chanWriter {
	return &chanWriter{lines: make(chan []byte, 64)}
}

func (w *chanWriter) Write(p []byte) (int, error) {
	cp := make([]byte, len(p))
	copy(cp, p)
	select {
	case w.lines <- cp:
	default:
		// Channel saturated (test stopped reading well past what it
		// needed) -- drop rather than block the producer forever.
	}
	return len(p), nil
}

// readLine reads one NDJSON line, decoded, with a bounded wait so a stalled
// producer fails the test instead of hanging the suite.
func readLine(t *testing.T, w *chanWriter) map[string]any {
	t.Helper()
	select {
	case b := <-w.lines:
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("line did not decode as JSON: %v\nraw: %s", err, b)
		}
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a stream line")
		return nil
	}
}

// setupStreamFixture registers one minimal, non-git project (a plain temp
// dir -- the git/gh/claude/vscode sources all tolerate a non-repo dir by
// returning no data, so FetchFresh completes instantly) under a fresh temp
// HOME, so streamConnOptions's real fetch succeeds fast and hermetically.
// Returns the project name.
func setupStreamFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "demo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "demo", WorkingDir: repo}); err != nil {
		t.Fatalf("register: %v", err)
	}
	return repo
}

// writeBackdatedCacheEntry writes a snapshot-cache.json directly (bypassing
// cache.Write, which always stamps Timestamp=now) with a Timestamp an hour
// in the past -- simulating the REAL scenario this fix targets: a snapshot
// left over from a prior session, long past streamConnOptions's own
// snapshot.Fetch(ctx) call's 5s cache-first TTL. Without backdating, a
// freshly cache.Write'n entry would ALSO be served back by that unrelated
// 5s cache on the very next Fetch call a few milliseconds later, making the
// "fresh" snapshot indistinguishable from the "stale" one by accident of
// timing rather than by the behavior under test.
func writeBackdatedCacheEntry(t *testing.T, projects []project.Project) {
	t.Helper()
	e := cache.Entry{
		SchemaVersion: cache.CurrentSchemaVersion,
		Projects:      projects,
		Timestamp:     time.Now().Add(-1 * time.Hour),
	}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatalf("marshal backdated entry: %v", err)
	}
	p := cache.Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatalf("write backdated cache entry: %v", err)
	}
}

// runStreamAndCollect starts streamConnOptions in the background and
// returns a function that reads the next decoded line, plus a stop
// function that cancels the context and waits for the goroutine to exit
// (failing the test if it returns a non-nil error, which would mean the
// encoder hit a real write failure rather than a clean ctx-cancel exit).
func runStreamAndCollect(t *testing.T) (next func() map[string]any, stop func()) {
	t.Helper()
	w := newChanWriter()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- streamConnOptions(ctx, w, time.Hour, false)
	}()
	return func() map[string]any { return readLine(t, w) }, func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("streamConnOptions returned a non-nil error after cancel: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("streamConnOptions did not exit within 5s of ctx cancel")
		}
	}
}

// TestStreamEmitsStaleSnapshotFirstThenFresh: with a snapshot persisted
// from a prior fetch, a cold connect emits hello, then a `snapshot` marked
// stale:true carrying the OLD data, then a second `snapshot` (no stale
// field) carrying the real live data.
func TestStreamEmitsStaleSnapshotFirstThenFresh(t *testing.T) {
	setupStreamFixture(t)
	writeBackdatedCacheEntry(t, []project.Project{{Name: "ghost-from-last-session", WorkingDir: "/tmp/ghost"}})

	next, stop := runStreamAndCollect(t)
	defer stop()

	hello := next()
	if hello["event"] != "hello" {
		t.Fatalf("first event = %v, want hello", hello["event"])
	}

	stale := next()
	if stale["event"] != "snapshot" {
		t.Fatalf("second event = %v, want snapshot", stale["event"])
	}
	if stale["stale"] != true {
		t.Fatalf("expected the second event to be marked stale:true, got %v", stale)
	}
	if _, ok := stale["as_of"]; !ok {
		t.Fatalf("stale snapshot missing as_of: %v", stale)
	}
	staleProjects, _ := json.Marshal(stale["projects"])
	if !strings.Contains(string(staleProjects), "ghost-from-last-session") {
		t.Fatalf("stale snapshot should carry the PERSISTED project list, got %s", staleProjects)
	}

	fresh := next()
	if fresh["event"] != "snapshot" {
		t.Fatalf("third event = %v, want snapshot", fresh["event"])
	}
	if _, ok := fresh["stale"]; ok {
		t.Fatalf("fresh snapshot must NOT carry a stale field, got %v", fresh)
	}
	freshProjects, _ := json.Marshal(fresh["projects"])
	if strings.Contains(string(freshProjects), "ghost-from-last-session") {
		t.Fatalf("fresh snapshot leaked the stale-only project: %s", freshProjects)
	}
	if !strings.Contains(string(freshProjects), "demo") {
		t.Fatalf("fresh snapshot missing the live registered project: %s", freshProjects)
	}
}

// TestStreamMissingPersistedSnapshotFallsBackToPriorBehavior: with no
// snapshot ever persisted (a brand-new support dir), the connect's first
// event after hello is the ordinary fresh snapshot directly -- no stale
// emission, matching today's behavior byte-for-byte. This must hold
// whether or not the stale-first-paint feature exists, so it also guards
// against a future regression in the "missing file" branch.
func TestStreamMissingPersistedSnapshotFallsBackToPriorBehavior(t *testing.T) {
	setupStreamFixture(t)
	// No cache.Write call: snapshot-cache.json does not exist.

	next, stop := runStreamAndCollect(t)
	defer stop()

	hello := next()
	if hello["event"] != "hello" {
		t.Fatalf("first event = %v, want hello", hello["event"])
	}
	first := next()
	if first["event"] != "snapshot" {
		t.Fatalf("second event = %v, want snapshot", first["event"])
	}
	if _, ok := first["stale"]; ok {
		t.Fatalf("with no persisted snapshot, the first snapshot must not be marked stale: %v", first)
	}
}

// TestStreamCorruptPersistedSnapshotIsQuarantined: a corrupt
// snapshot-cache.json must not break the stream (no stale emission, the
// fresh snapshot still arrives), and the corrupt bytes must survive in a
// sibling .corrupt file per the contract-resilience doctrine (CLAUDE.md:
// "Corruption is quarantined, never returned as empty and then
// overwritten").
func TestStreamCorruptPersistedSnapshotIsQuarantined(t *testing.T) {
	setupStreamFixture(t)

	p := cache.Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}

	next, stop := runStreamAndCollect(t)
	defer stop()

	hello := next()
	if hello["event"] != "hello" {
		t.Fatalf("first event = %v, want hello", hello["event"])
	}
	first := next()
	if first["event"] != "snapshot" {
		t.Fatalf("second event = %v, want snapshot", first["event"])
	}
	if _, ok := first["stale"]; ok {
		t.Fatalf("a corrupt persisted file must not produce a stale emission: %v", first)
	}

	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Fatalf("corrupt cache file was not quarantined to %s.corrupt: %v", p, err)
	}
}

// TestStreamStaleSnapshotNeverAttentionDiffs: the persisted (stale)
// snapshot names a project in ATTENTION (Error set), while the LIVE
// registry has no such project (so the real fetch's bucket for anything
// resembling it is simply absent, not "left attention"). No
// attention_enter or attention_leave event may ever be emitted from the
// stale emission or from the transition into the first fresh snapshot --
// exactly like the pre-existing contract that the very first snapshot of a
// connection never diffs (it seeds the baseline silently). Reading every
// line up to and past both snapshots and the one-time approvals event
// proves no enter/leave slipped out.
func TestStreamStaleSnapshotNeverAttentionDiffs(t *testing.T) {
	setupStreamFixture(t)
	writeBackdatedCacheEntry(t, []project.Project{{Name: "demo", WorkingDir: "/tmp/demo", Error: "stale failure from last session"}})

	w := newChanWriter()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- streamConnOptions(ctx, w, time.Hour, false) }()

	// Read raw lines directly off the channel here, in the TEST's own
	// goroutine -- t.Fatal/t.Fatalf must never be called from a goroutine
	// other than the test's (testing.T's documented contract), so unlike
	// the other cases in this file this test does its own bounded read
	// loop instead of going through readLine/next.
	var sawEvents []string
	timeout := time.After(5 * time.Second)
readLoop:
	for i := 0; i < 6; i++ { // hello, stale snapshot, fresh snapshot, approvals, + headroom
		select {
		case b := <-w.lines:
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatalf("line did not decode as JSON: %v\nraw: %s", err, b)
			}
			ev, _ := m["event"].(string)
			sawEvents = append(sawEvents, ev)
			if ev == "approvals" {
				break readLoop // nothing else should arrive before we stop (interval=1h)
			}
		case <-timeout:
			t.Fatalf("did not observe the expected startup event sequence in time; saw so far: %v", sawEvents)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("streamConnOptions returned a non-nil error after cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("streamConnOptions did not exit within 5s of ctx cancel")
	}

	for _, ev := range sawEvents {
		if ev == "attention_enter" || ev == "attention_leave" {
			t.Fatalf("stale-snapshot startup must never fire attention_enter/leave, got sequence %v", sawEvents)
		}
	}
	if len(sawEvents) == 0 || sawEvents[0] != "hello" {
		t.Fatalf("unexpected startup sequence: %v", sawEvents)
	}
}
