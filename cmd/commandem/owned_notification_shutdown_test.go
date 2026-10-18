package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentreminders"
)

// The real cmdNotify closure routes through runNotifyWithOwnedWatcher. These
// tests exercise that extracted production lifecycle and the actual reminder
// watcher, using only the test executable as a controlled notification child.
func TestOwnedNotificationCommandJoinsWatcherOnAttentionReturn(t *testing.T) {
	f := newOwnedNotificationChildFixture(t, "block")
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	store := agentreminders.New(filepath.Join(t.TempDir(), "owned.json"))
	for i := 0; i < 2; i++ {
		if _, err := store.Add(agentreminders.Reminder{Project: "Fixture", ProjectRoot: t.TempDir(), Owner: "fixture-agent", Text: "synthetic shutdown", DueAt: now.Add(time.Minute)}, now); err != nil {
			t.Fatal(err)
		}
	}
	type invocation struct {
		inv notificationInvocation
		err error
	}
	invoked := make(chan invocation, 1)
	joined := make(chan struct{}, 1)
	watcherJoined := false
	defer func() {
		cancel()
		if !watcherJoined {
			select {
			case <-joined:
				watcherJoined = true
			case <-time.After(10 * time.Second):
				f.release()
				t.Error("INVALID shutdown cleanup: owned watcher required safety release")
				select {
				case <-joined:
					watcherJoined = true
				case <-time.After(10 * time.Second):
					t.Error("INVALID shutdown cleanup: owned watcher did not join")
				}
			}
		}
		f.release()
	}()

	type readiness struct {
		r   ownedNotificationFixtureReceipt
		err error
	}
	ready := make(chan readiness, 1)
	go func() { r, err := f.receipt(); ready <- readiness{r, err} }()
	var child ownedNotificationFixtureReceipt
	transport := ownedNotificationTransport{resolve: func(string) (string, error) { return os.Args[0], nil }, prepare: f.prepare}
	spec := desktopNotificationCommand{program: "owned-fixture", args: []string{"synthetic-command-shutdown"}}
	code := runNotifyWithOwnedWatcher(ctx, func(watcherCtx context.Context) {
		runOwnedReminderWatcher(watcherCtx, time.Hour, store, func(agentreminders.Reminder) string { return "" }, func(string, string) error {
			inv, err := transport.invoke(watcherCtx, spec)
			invoked <- invocation{inv, err}
			return err
		}, func() time.Time { return now.Add(time.Hour) })
		joined <- struct{}{}
	}, func(context.Context) int {
		select {
		case receipt := <-ready:
			if receipt.err != nil || receipt.r.PID == 0 || !reflect.DeepEqual(receipt.r.Args, spec.args) {
				t.Errorf("INVALID attention callback: child treatment missing: %+v %v", receipt.r, receipt.err)
				cancel()
			}
			child = receipt.r
		case <-joined:
			watcherJoined = true
			t.Error("INVALID attention callback: watcher exited before child readiness")
			cancel()
		case <-time.After(10 * time.Second):
			t.Error("INVALID attention callback: child readiness watchdog expired")
			cancel()
		}
		return 37
	})
	if code != 37 {
		t.Errorf("attention return code changed: got %d", code)
	}
	if ctx.Err() != nil {
		t.Error("command helper cancelled the original parent rather than its owned child context")
	}
	select {
	case <-joined:
		watcherJoined = true
		t.Logf("OWNED_SHUTDOWN parent_live=%t child_pid=%d watcher_joined_at_return=true", ctx.Err() == nil, child.PID)
	default:
		t.Error("notify command returned before owned watcher Wait completed")
		t.Logf("OWNED_SHUTDOWN parent_live=%t child_pid=%d watcher_joined_at_return=false", ctx.Err() == nil, child.PID)
		cancel()
		select {
		case <-joined:
			watcherJoined = true
		case <-time.After(10 * time.Second):
			t.Fatal("INVALID baseline cleanup: cancelled exact owned child did not join")
		}
	}
	select {
	case out := <-invoked:
		if out.inv.PID != child.PID || out.inv.Starts != 1 || out.inv.Waits != 1 || out.inv.AdapterAccepted || !errors.Is(out.err, agentreminders.ErrNotificationOutcomeUnknown) {
			t.Errorf("owned child was not exactly joined as interrupted/unknown: %+v %v", out.inv, out.err)
		}
		t.Logf("OWNED_SHUTDOWN_CHILD pid=%d starts=%d waits=%d adapter_accepted=%t display=UNOBSERVED", out.inv.PID, out.inv.Starts, out.inv.Waits, out.inv.AdapterAccepted)
	default:
		t.Fatal("owned watcher joined without exact child invocation receipt")
	}
	rows, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]int{}
	for _, r := range rows {
		states[r.State]++
	}
	if len(rows) != 2 || states[agentreminders.Claimed] != 1 || states[agentreminders.Pending] != 1 || len(states) != 2 {
		t.Errorf("shutdown fabricated terminal delivery or claimed due remainder: %v", states)
	}
}

func TestOwnedNotificationCommandHealthyCompletedChild(t *testing.T) {
	f := newOwnedNotificationChildFixture(t, "accept")
	type result struct {
		inv notificationInvocation
		err error
	}
	completed := make(chan result, 1)
	var out result
	code := runNotifyWithOwnedWatcher(context.Background(), func(ctx context.Context) {
		inv, err := (ownedNotificationTransport{resolve: func(string) (string, error) { return os.Args[0], nil }, prepare: f.prepare}).invoke(ctx, desktopNotificationCommand{program: "owned-fixture", args: []string{"synthetic-healthy-command"}})
		completed <- result{inv, err}
	}, func(context.Context) int {
		select {
		case out = <-completed:
		case <-time.After(10 * time.Second):
			t.Error("INVALID healthy child completion watchdog expired")
		}
		return 19
	})
	if code != 19 || out.err != nil || out.inv.Starts != 1 || out.inv.Waits != 1 || !out.inv.AdapterAccepted {
		t.Fatalf("healthy completed child/attention changed: code=%d inv=%+v err=%v", code, out.inv, out.err)
	}
	child, err := f.receipt()
	if err != nil || child.PID != out.inv.PID || !reflect.DeepEqual(child.Args, []string{"synthetic-healthy-command"}) {
		t.Fatal("healthy child exact delivery receipt missing")
	}
}

func TestOwnedNotificationCommandIdleWatcherPreservesAttention(t *testing.T) {
	finished := make(chan struct{})
	code := runNotifyWithOwnedWatcher(context.Background(), func(ctx context.Context) {
		runOwnedReminderWatcher(ctx, 0, nil, nil, nil, nil)
		close(finished)
	}, func(context.Context) int {
		select {
		case <-finished:
		case <-time.After(10 * time.Second):
			t.Error("INVALID idle watcher completion watchdog expired")
		}
		return 23
	})
	if code != 23 {
		t.Fatal("idle watcher changed attention return code")
	}
}

func TestOwnedNotificationCommandParentCancellation(t *testing.T) {
	f := newOwnedNotificationChildFixture(t, "block")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		inv notificationInvocation
		err error
	}
	completed := make(chan result, 1)
	type readiness struct {
		r   ownedNotificationFixtureReceipt
		err error
	}
	ready := make(chan readiness, 1)
	go func() { r, err := f.receipt(); ready <- readiness{r, err} }()
	var child ownedNotificationFixtureReceipt
	var out result
	code := runNotifyWithOwnedWatcher(ctx, func(childCtx context.Context) {
		inv, err := (ownedNotificationTransport{resolve: func(string) (string, error) { return os.Args[0], nil }, prepare: f.prepare}).invoke(childCtx, desktopNotificationCommand{program: "owned-fixture", args: []string{"synthetic-parent-cancel"}})
		completed <- result{inv, err}
	}, func(context.Context) int {
		select {
		case r := <-ready:
			if r.err != nil || r.r.PID == 0 || !reflect.DeepEqual(r.r.Args, []string{"synthetic-parent-cancel"}) {
				t.Error("INVALID parent cancellation child receipt")
			}
			child = r.r
		case <-time.After(10 * time.Second):
			t.Error("INVALID parent cancellation readiness watchdog expired")
		}
		cancel()
		select {
		case out = <-completed:
		case <-time.After(10 * time.Second):
			f.release()
			t.Error("INVALID parent cancellation join required safety release")
			select {
			case out = <-completed:
			case <-time.After(10 * time.Second):
				t.Error("INVALID parent cancellation child did not join")
			}
		}
		return 29
	})
	if code != 29 || !errors.Is(ctx.Err(), context.Canceled) || out.inv.PID != child.PID || out.inv.Starts != 1 || out.inv.Waits != 1 || out.inv.AdapterAccepted || !errors.Is(out.err, agentreminders.ErrNotificationOutcomeUnknown) || !errors.Is(out.err, context.Canceled) {
		t.Fatalf("parent cancellation result changed: code=%d child=%+v inv=%+v err=%v", code, child, out.inv, out.err)
	}
}
