package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/deployalert"
	"github.com/CommandemAI/commandem/internal/outbox"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

type routeHarness struct {
	path     string
	running  bool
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
	notifyAppRunning = func() bool { return h.running }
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
		h.running = true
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

	h.running = true
	sendDeployFailures(p, send)
	if len(sent) != 0 {
		t.Fatalf("no Go banner while the app runs (it claims and posts natively): %v", sent)
	}
	// The failure was not claimed, so if the app is gone the next poll still
	// announces it, exactly once.
	h.running = false
	p.Forget()
	sendDeployFailures(p, send)
	sendDeployFailures(p, send)
	if len(sent) != 1 {
		t.Fatalf("want the unclaimed failure announced once after the app closed, got %v", sent)
	}
}

func TestAttentionBannersAreSkippedWhileTheAppRunsOnlyForGatedWatchers(t *testing.T) {
	h := newRouteHarness(t)
	h.running = true
	_, sent := runOneAttentionEntry(t, true)
	if sent != 0 {
		t.Fatalf("gated (production) watcher must not banner while the app runs, sent %d", sent)
	}
	h.running = false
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
