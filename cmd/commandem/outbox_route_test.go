package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/deployalert"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/outbox"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/support"
)

type routeHarness struct {
	path     string
	running  atomic.Bool
	banners  []string
	sendErr  error
	restores []func()
}

func newRouteHarness(t *testing.T) *routeHarness {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("outbox routing is the macOS path")
	}
	h := &routeHarness{path: filepath.Join(t.TempDir(), outbox.FileName)}
	oldRun, oldSend, oldPath := notifyAppRunning, osascriptSend, outboxPath
	notifyAppRunning = func() bool { return h.running.Load() }
	osascriptSend = func(title, body string) error {
		h.banners = append(h.banners, title+"|"+body)
		return h.sendErr
	}
	outboxPath = func() string { return h.path }
	t.Cleanup(func() { notifyAppRunning, osascriptSend, outboxPath = oldRun, oldSend, oldPath })
	return h
}

func TestClosedAppMustDeliverKindsUseOsascriptOnceAndAreClaimed(t *testing.T) {
	for _, kind := range []string{outbox.KindSignIn, outbox.KindDeploymentCap} {
		h := newRouteHarness(t)
		if err := outboxSender(kind, "notifications")("title", "body"); err != nil {
			t.Fatal(err)
		}
		if len(h.banners) != 1 {
			t.Fatalf("%s: want one osascript banner while the app is closed, got %v", kind, h.banners)
		}
		if left := outbox.Unclaimed(h.path); len(left) != 0 {
			t.Fatalf("%s: osascript delivery must claim the note so the app never reposts it: %+v", kind, left)
		}
	}
}

func TestClosedAppOtherKindsWaitForTheApp(t *testing.T) {
	for _, kind := range []string{outbox.KindCLIHealth, outbox.KindClaudeVersion, outbox.KindDirectiveSync, outbox.KindScreenshot} {
		h := newRouteHarness(t)
		if err := outboxSender(kind, "")("title", "body"); err != nil {
			t.Fatal(err)
		}
		if len(h.banners) != 0 {
			t.Fatalf("%s: must not osascript, got %v", kind, h.banners)
		}
		left := outbox.Unclaimed(h.path)
		if len(left) != 1 || left[0].Kind != kind || left[0].Level != outbox.LevelQuiet {
			t.Fatalf("%s: want one quiet waiting note, got %+v", kind, left)
		}
	}
}

func TestRunningAppGetsTheNoteAndNoOsascript(t *testing.T) {
	for _, kind := range []string{outbox.KindSignIn, outbox.KindDeploymentCap, outbox.KindCLIHealth} {
		h := newRouteHarness(t)
		h.running.Store(true)
		_ = outboxSender(kind, "notifications")("t", "b")
		if len(h.banners) != 0 {
			t.Fatalf("%s: a running app posts natively; got osascript %v", kind, h.banners)
		}
		left := outbox.Unclaimed(h.path)
		if len(left) != 1 || left[0].Destination != "notifications" {
			t.Fatalf("%s: want one unclaimed note with a destination, got %+v", kind, left)
		}
	}
}

func TestAppClaimingFirstStopsTheOsascriptFallback(t *testing.T) {
	h := newRouteHarness(t)
	// The app launches between Go's append and its claim: model it by having
	// the probe (which runs after the append) also be the moment the app
	// claims the note.
	notifyAppRunning = func() bool {
		for _, n := range outbox.Unclaimed(h.path) {
			_, _ = outbox.Claim(h.path, n.ID, "app", time.Now())
		}
		return false // the probe itself still said "closed"
	}
	_ = outboxSender(outbox.KindSignIn, "notifications")("t", "b")
	if len(h.banners) != 0 {
		t.Fatalf("a note the app already claimed must not also be bannered: %v", h.banners)
	}
}

func TestAppendFailureStillDeliversMustDeliverWhenClosed(t *testing.T) {
	h := newRouteHarness(t)
	outboxPath = func() string { return "/dev/null/blocked/outbox.jsonl" }
	_ = outboxSender(outbox.KindSignIn, "notifications")("t", "b")
	if len(h.banners) != 1 {
		t.Fatalf("an unusable outbox must not lose a sign-in alert, got %v", h.banners)
	}
}

func TestDeployFailuresAreLeftUnclaimedWhileTheAppRuns(t *testing.T) {
	h := newRouteHarness(t)
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	p := &deployalert.Poller{Channel: deployalert.ChannelDesktop}
	p.Next(time.Now()) // baseline
	line := `{"ts":"` + time.Now().UTC().Add(time.Second).Format(time.RFC3339) + `","project":"api","version":"v1","ok":false}` + "\n"
	if err := os.WriteFile(filepath.Join(home, "deploys.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	var sent []string
	send := func(project, reason string) error { sent = append(sent, project); return nil }

	h.running.Store(true)
	sendDeployFailures(p, send)
	if len(sent) != 0 {
		t.Fatalf("no Go banner while the app runs (it claims and posts natively): %v", sent)
	}
	// The failure was not claimed, so if the app is gone the next poll still
	// announces it, exactly once.
	h.running.Store(false)
	p.Forget()
	sendDeployFailures(p, send)
	sendDeployFailures(p, send)
	if len(sent) != 1 {
		t.Fatalf("want the unclaimed failure announced once after the app closed, got %v", sent)
	}
}

func TestAttentionBannersAreSkippedWhileTheAppRunsOnlyForGatedWatchers(t *testing.T) {
	h := newRouteHarness(t)
	h.running.Store(true)
	_, sent := runOneAttentionEntry(t, true)
	if sent != 0 {
		t.Fatalf("gated (production) watcher must not banner while the app runs, sent %d", sent)
	}
	h.running.Store(false)
	if _, sent = runOneAttentionEntry(t, true); sent != 1 {
		t.Fatalf("app closed: an approval must still banner via osascript, sent %d", sent)
	}
}

// runOneAttentionEntry drives the real gated watcher through one tick in which
// a project blocked on an approval enters attention, and counts sends.
func runOneAttentionEntry(t *testing.T, gated bool) (struct{}, int) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	tick0 := &snapshot.Snapshot{Projects: []project.Project{{Name: "idle", WorkingDir: "/tmp/idle"}}}
	tick1 := &snapshot.Snapshot{Projects: []project.Project{
		{Name: "idle", WorkingDir: "/tmp/idle"},
		{Name: "approval-proj", WorkingDir: "/tmp/a", PendingApprovals: 1},
	}}
	var mu sync.Mutex
	calls, sent := 0, 0
	fetch := func(context.Context) (*snapshot.Snapshot, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return tick0, nil
		}
		return tick1, nil
	}
	send := func(string, string) error { mu.Lock(); sent++; mu.Unlock(); return nil }
	var gate interruptGate
	if gated {
		gate = func(project.Project) bool { return true }
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- runNotifyWatcherGated(ctx, 10*time.Millisecond, fetch, send, gate) }()
	time.Sleep(300 * time.Millisecond)
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	return struct{}{}, sent
}

// The app was trusted to announce an approval and then quit while it was still
// pending: notify must banner it once at that transition, not lose it.
func TestSkippedAttentionIsBanneredOnceWhenTheAppQuits(t *testing.T) {
	h := newRouteHarness(t)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	h.running.Store(true)
	tick0 := &snapshot.Snapshot{Projects: []project.Project{{Name: "idle", WorkingDir: "/tmp/idle"}}}
	tick1 := &snapshot.Snapshot{Projects: []project.Project{
		{Name: "idle", WorkingDir: "/tmp/idle"},
		{Name: "approval-proj", WorkingDir: "/tmp/a", PendingApprovals: 1},
	}}
	var mu sync.Mutex
	calls, sent := 0, 0
	fetch := func(context.Context) (*snapshot.Snapshot, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return tick0, nil
		}
		return tick1, nil
	}
	send := func(string, string) error { mu.Lock(); sent++; mu.Unlock(); return nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- runNotifyWatcherGated(ctx, 10*time.Millisecond, fetch, send, func(project.Project) bool { return true })
	}()
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	if sent != 0 {
		mu.Unlock()
		t.Fatalf("no banner while the app runs, sent %d", sent)
	}
	mu.Unlock()
	h.running.Store(false) // the app quits; the approval is still pending
	time.Sleep(300 * time.Millisecond)
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if sent != 1 {
		t.Fatalf("want exactly one banner after the app quit, got %d", sent)
	}
}

func TestSkippedAttentionThatResolvedWhileTheAppRanIsNotBannered(t *testing.T) {
	h := newRouteHarness(t)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	h.running.Store(true)
	idle := []project.Project{{Name: "idle", WorkingDir: "/tmp/idle"}}
	withApproval := append(append([]project.Project{}, idle...), project.Project{Name: "a", WorkingDir: "/tmp/a", PendingApprovals: 1})
	var mu sync.Mutex
	calls, sent := 0, 0
	fetch := func(context.Context) (*snapshot.Snapshot, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		switch {
		case calls == 1:
			return &snapshot.Snapshot{Projects: idle}, nil
		case calls < 8:
			return &snapshot.Snapshot{Projects: withApproval}, nil
		}
		return &snapshot.Snapshot{Projects: idle}, nil // answered in the app
	}
	send := func(string, string) error { mu.Lock(); sent++; mu.Unlock(); return nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- runNotifyWatcherGated(ctx, 10*time.Millisecond, fetch, send, func(project.Project) bool { return true })
	}()
	time.Sleep(250 * time.Millisecond)
	h.running.Store(false)
	time.Sleep(150 * time.Millisecond)
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if sent != 0 {
		t.Fatalf("an approval answered while the app ran must not banner later, sent %d", sent)
	}
}

func TestNonDarwinRouteRespectsInterruptsAndJournalsAttempts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	oldOS, oldSend := routeNoteOS, osascriptSend
	routeNoteOS = "linux"
	calls := 0
	osascriptSend = func(title, body string) error { calls++; return nil }
	defer func() { routeNoteOS, osascriptSend = oldOS, oldSend }()
	if err := support.SavePreferences(support.Preferences{Interrupts: "approvals"}); err != nil {
		t.Fatal(err)
	}
	if err := routeNote(outbox.KindDirectiveSync, "synthetic", "synthetic", ""); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Errorf("quiet note bypassed interrupt gate: %d", calls)
	}
	if err := support.SavePreferences(support.Preferences{Interrupts: "all"}); err != nil {
		t.Fatal(err)
	}
	before := calls
	if err := routeNote(outbox.KindDirectiveSync, "synthetic", "synthetic", ""); err != nil {
		t.Fatal(err)
	}
	events, _ := interactionevents.Read(interactionevents.NotificationJournal().Path)
	if calls != before+1 || len(events) != 2 || events[0].Source != "directive_sync" || events[1].Stage != "submitted" {
		t.Errorf("allowed banner not journaled: calls=%d events=%+v", calls, events)
	}
	if err := support.SavePreferences(support.Preferences{Interrupts: "approvals"}); err != nil {
		t.Fatal(err)
	}
	before = calls
	if err := routeNote(outbox.KindSignIn, "synthetic", "synthetic", ""); err != nil {
		t.Fatal(err)
	}
	if calls != before+1 {
		t.Errorf("must-deliver owner capability removed: %d", calls)
	}
}

func TestPersistedOutboxRetentionFailureDoesNotLeaveDuplicateAlert(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	h := newRouteHarness(t)
	// Existing files remain appendable, but atomic retention rewrites cannot
	// create a scratch file in this owned directory. No live disk fault injected.
	if err := os.WriteFile(h.path, []byte(strings.Repeat(`{"v":1,"type":"claim","id":"old"}`+"\n", outbox.MaxLines)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.path+".lck", nil, 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(h.path)
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	if err := routeNote(outbox.KindSignIn, "synthetic", "synthetic", "notifications"); err != nil {
		t.Fatalf("stored note delivery failed: %v", err)
	}
	if len(h.banners) != 1 {
		t.Fatalf("must deliver exactly once now: %+v", h.banners)
	}
	if pending := outbox.Unclaimed(h.path); len(pending) != 0 {
		t.Fatalf("already bannered note remains for a second delivery: %+v", pending)
	}
	raw, _ := os.ReadFile(h.path)
	if !strings.Contains(string(raw), `"by":"osascript"`) {
		t.Fatalf("fallback delivery has no durable claim")
	}
}
