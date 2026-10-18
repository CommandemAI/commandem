package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentreminders"
)

type ownedNotificationFixtureReceipt struct {
	PID  int      `json:"pid"`
	Args []string `json:"args"`
}

func init() {
	mode := os.Getenv("COMMANDEM_OWNED_NOTIFICATION_FIXTURE")
	if mode == "" {
		return
	}
	ready := os.NewFile(3, "owned-notification-ready")
	release := os.NewFile(4, "owned-notification-release")
	if ready == nil || release == nil {
		os.Exit(91)
	}
	if err := json.NewEncoder(ready).Encode(ownedNotificationFixtureReceipt{PID: os.Getpid(), Args: os.Args[1:]}); err != nil {
		os.Exit(92)
	}
	_ = ready.Close()
	if mode == "block" {
		_, _ = io.Copy(io.Discard, io.LimitReader(release, 1))
	}
	_ = release.Close()
	if mode == "failure" {
		os.Exit(17)
	}
	if mode != "accept" && mode != "block" {
		os.Exit(93)
	}
	os.Exit(0)
}

func TestOwnedNotificationSharedPlatformArgv(t *testing.T) {
	for _, tc := range []struct {
		platform, program string
		args              []string
	}{
		{"darwin", "osascript", []string{"-e", `display notification "Fixture: quotes \" and \\ path" with title "Commandem"`}},
		{"linux", "notify-send", []string{"Commandem", `Fixture: quotes " and \ path`}},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			spec, err := desktopNotificationCommandFor(tc.platform, "Fixture", `quotes " and \ path`)
			if err != nil || spec.program != tc.program || !reflect.DeepEqual(spec.args, tc.args) {
				t.Fatalf("shared argv factory changed platform literals: %+v err=%v", spec, err)
			}
		})
	}
	if _, err := desktopNotificationCommandFor("windows", "Fixture", "body"); err == nil || err.Error() != "desktop notification: not supported on Windows yet" {
		t.Fatal("Windows unsupported behavior changed")
	}
}

func TestOwnedNotificationUnavailableRequiresTypedOutcome(t *testing.T) {
	calls := 0
	transport := ownedNotificationTransport{resolve: func(name string) (string, error) {
		calls++
		if name != "notify-send" {
			t.Fatal("wrong requested binary")
		}
		return "", errors.New("synthetic-private-resolver-canary")
	}, prepare: func(context.Context, *exec.Cmd) error {
		t.Fatal("missing resolver reached child preparation")
		return nil
	}}
	inv, err := transport.invoke(context.Background(), desktopNotificationCommand{program: "notify-send", args: []string{"Commandem", "Fixture: body"}})
	if !errors.Is(err, agentreminders.ErrNotificationUnavailable) || calls != 1 || inv.ResolverCalls != 1 || inv.Starts != 0 || inv.Waits != 0 || inv.AdapterAccepted {
		t.Fatalf("unavailable incorrectly reported success/attempt: inv=%+v err=%v", inv, err)
	}
	if err != nil && strings.Contains(err.Error(), "synthetic-private") {
		t.Fatal("resolver diagnostic exposed raw details")
	}
}

type ownedNotificationChildFixture struct {
	readyR, readyW, releaseR, releaseW *os.File
	home, mode                         string
	once                               sync.Once
	deadline                           time.Time
	bounded                            bool
}

func newOwnedNotificationChildFixture(t *testing.T, mode string) *ownedNotificationChildFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("controlled fixture uses Unix inherited pipes; no Windows runtime claim")
	}
	f := &ownedNotificationChildFixture{home: t.TempDir(), mode: mode}
	var err error
	f.readyR, f.readyW, err = os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	f.releaseR, f.releaseW, err = os.Pipe()
	if err != nil {
		f.readyR.Close()
		f.readyW.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { f.release(); _ = f.readyR.Close(); _ = f.readyW.Close(); _ = f.releaseR.Close() })
	return f
}

func (f *ownedNotificationChildFixture) release() { f.once.Do(func() { _ = f.releaseW.Close() }) }

func (f *ownedNotificationChildFixture) prepare(ctx context.Context, cmd *exec.Cmd) error {
	f.deadline, f.bounded = ctx.Deadline()
	cmd.ExtraFiles = []*os.File{f.readyW, f.releaseR}
	cmd.Env = []string{"HOME=" + f.home, "USERPROFILE=" + f.home, "COMMANDEM_HOME=" + filepath.Join(f.home, "commandem"), "COMMANDEM_NO_DOTENV=1", "PATH=", "COMMANDEM_OWNED_NOTIFICATION_FIXTURE=" + f.mode}
	return nil
}

func (f *ownedNotificationChildFixture) receipt() (ownedNotificationFixtureReceipt, error) {
	var r ownedNotificationFixtureReceipt
	err := json.NewDecoder(f.readyR).Decode(&r)
	return r, err
}

func TestOwnedNotificationHealthyRealFakeChild(t *testing.T) {
	for _, tc := range []struct {
		name        string
		parentBound time.Duration
		earlier     bool
	}{
		{"own_bound", time.Minute, false}, {"earlier_parent", 9 * time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOwnedNotificationChildFixture(t, "accept")
			requested := ""
			transport := ownedNotificationTransport{resolve: func(name string) (string, error) { requested = name; return os.Args[0], nil }, prepare: f.prepare}
			spec, err := desktopNotificationCommandFor("darwin", "Fixture", "synthetic reminder")
			if err != nil {
				t.Fatal(err)
			}
			parentDeadline := time.Now().Add(tc.parentBound)
			ctx, cancel := context.WithDeadline(context.Background(), parentDeadline)
			defer cancel()
			inv, err := transport.invoke(ctx, spec)
			if err != nil || inv.Starts != 1 || inv.Waits != 1 || !inv.AdapterAccepted {
				t.Fatalf("healthy fake invocation=%+v err=%v", inv, err)
			}
			r, err := f.receipt()
			if err != nil {
				t.Fatal(err)
			}
			if requested != "osascript" || r.PID != inv.PID || !reflect.DeepEqual(r.Args, spec.args) {
				t.Fatal("real fake child did not receive exact platform argv")
			}
			if !f.bounded || f.deadline.After(parentDeadline) {
				t.Fatal("child deadline exceeded parent")
			}
			if tc.earlier && !f.deadline.Equal(parentDeadline) {
				t.Fatal("earlier parent deadline was not retained")
			}
			if !tc.earlier && !f.deadline.Before(parentDeadline) {
				t.Fatal("child lacks its own tighter bound")
			}
			t.Logf("OWNED_NOTIFICATION_HELPER pid=%d starts=%d waits=%d adapter_accepted=%t display=UNOBSERVED", inv.PID, inv.Starts, inv.Waits, inv.AdapterAccepted)
		})
	}
}

func TestOwnedNotificationFailedRealFakeChildIsNotAccepted(t *testing.T) {
	f := newOwnedNotificationChildFixture(t, "failure")
	inv, err := (ownedNotificationTransport{resolve: func(string) (string, error) { return os.Args[0], nil }, prepare: f.prepare}).invoke(context.Background(), desktopNotificationCommand{program: "owned-fixture", args: []string{"synthetic-failure"}})
	if !errors.Is(err, errNotificationInvocation) || inv.Starts != 1 || inv.Waits != 1 || inv.AdapterAccepted {
		t.Fatalf("failed child invented acceptance: %+v %v", inv, err)
	}
	r, err := f.receipt()
	if err != nil || r.PID != inv.PID || !reflect.DeepEqual(r.Args, []string{"synthetic-failure"}) {
		t.Fatal("failed child treatment was not delivered")
	}
}

func TestOwnedNotificationPreCancelledParentStartsNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	transport := ownedNotificationTransport{resolve: func(string) (string, error) { t.Fatal("cancelled parent reached resolver"); return "", nil }}
	inv, err := transport.invoke(ctx, desktopNotificationCommand{program: "never-resolved"})
	if !errors.Is(err, context.Canceled) || inv.ResolverCalls != 0 || inv.Starts != 0 || inv.Waits != 0 {
		t.Fatalf("cancelled parent admitted work: %+v %v", inv, err)
	}
}

type controlledNotificationDeadline struct{ done chan struct{} }

func (c *controlledNotificationDeadline) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *controlledNotificationDeadline) Done() <-chan struct{}       { return c.done }
func (c *controlledNotificationDeadline) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}
func (c *controlledNotificationDeadline) Value(any) any { return nil }

func TestOwnedNotificationStartedChildStopsWithoutFixtureRelease(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			f := newOwnedNotificationChildFixture(t, "block")
			var parent context.Context
			var interrupt func()
			if mode == "deadline" {
				controlled := &controlledNotificationDeadline{done: make(chan struct{})}
				parent = controlled
				var once sync.Once
				interrupt = func() { once.Do(func() { close(controlled.done) }) }
			} else {
				ctx, cancel := context.WithCancel(context.Background())
				parent = ctx
				interrupt = cancel
			}
			defer interrupt()
			transport := ownedNotificationTransport{resolve: func(string) (string, error) { return os.Args[0], nil }, prepare: f.prepare}
			spec := desktopNotificationCommand{program: "owned-fixture", args: []string{"synthetic-no-OS-notifier"}}
			type outcome struct {
				inv notificationInvocation
				err error
			}
			done := make(chan outcome, 1)
			go func() { inv, err := transport.invoke(parent, spec); done <- outcome{inv, err} }()
			waited := false
			defer func() {
				interrupt()
				f.release()
				if !waited {
					select {
					case <-done:
					case <-time.After(10 * time.Second):
						t.Error("owned fake transport cleanup did not return")
					}
				}
			}()
			type readiness struct {
				receipt ownedNotificationFixtureReceipt
				err     error
			}
			ready := make(chan readiness, 1)
			go func() { r, err := f.receipt(); ready <- readiness{r, err} }()
			var receipt ownedNotificationFixtureReceipt
			select {
			case r := <-ready:
				if r.err != nil {
					t.Fatal(r.err)
				}
				receipt = r.receipt
			case out := <-done:
				waited = true
				t.Fatalf("fixture never became ready: %+v %v", out.inv, out.err)
			case <-time.After(10 * time.Second):
				t.Fatal("fixture readiness watchdog expired")
			}
			if receipt.PID == 0 || !reflect.DeepEqual(receipt.Args, spec.args) {
				t.Fatal("started-child treatment was not delivered")
			}
			interrupt()
			var out outcome
			prompt := true
			select {
			case out = <-done:
				waited = true
			case <-time.After(10 * time.Second):
				prompt = false
				f.release()
				select {
				case out = <-done:
					waited = true
				case <-time.After(10 * time.Second):
					t.Fatal("fixture release did not reap owned child")
				}
			}
			if !prompt {
				t.Error("new-feature transport ignored context and required fixture release")
			}
			if out.inv.Starts != 1 || out.inv.Waits != 1 || out.inv.PID != receipt.PID || out.inv.AdapterAccepted || !errors.Is(out.err, agentreminders.ErrNotificationOutcomeUnknown) {
				t.Fatalf("interruption was not reaped/unknown: %+v %v", out.inv, out.err)
			}
			if mode == "deadline" && !errors.Is(out.err, context.DeadlineExceeded) {
				t.Fatal("controlled deadline reason was lost")
			}
			if mode == "cancel" && !errors.Is(out.err, context.Canceled) {
				t.Fatal("controlled cancellation reason was lost")
			}
			t.Logf("OWNED_NOTIFICATION_INTERRUPTED pid=%d starts=%d waits=%d fixture_release_required=%t display=UNOBSERVED", receipt.PID, out.inv.Starts, out.inv.Waits, !prompt)
		})
	}
}

func TestOwnedNotificationFailedStartHasZeroChildStarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic-private-start-canary")
	if err := os.WriteFile(path, []byte("not executable"), 0600); err != nil {
		t.Fatal(err)
	}
	inv, err := (ownedNotificationTransport{resolve: func(string) (string, error) { return path, nil }}).invoke(context.Background(), desktopNotificationCommand{program: "fixture"})
	if !errors.Is(err, errNotificationInvocation) || inv.Starts != 0 || inv.Waits != 0 || inv.AdapterAccepted {
		t.Fatalf("failed Start fabricated child invocation: %+v %v", inv, err)
	}
	if strings.Contains(err.Error(), "synthetic-private") {
		t.Fatal("start error exposed raw path")
	}
}

// This combines the real controlled child and durable store rather than merely
// injecting a typed transport error. The unbounded baseline is intentionally
// released only by the safety watchdog, never accepted as a timely shutdown.
func TestOwnedNotificationRealChildStoreCancellationPreservesRemainder(t *testing.T) {
	f := newOwnedNotificationChildFixture(t, "block")
	path := filepath.Join(t.TempDir(), "owned.json")
	store := agentreminders.New(path)
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		if _, err := store.Add(agentreminders.Reminder{Project: "Fixture", ProjectRoot: t.TempDir(), Owner: "fixture-agent", Text: "synthetic reminder", DueAt: now.Add(time.Minute)}, now); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	transport := ownedNotificationTransport{resolve: func(string) (string, error) { return os.Args[0], nil }, prepare: f.prepare}
	spec := desktopNotificationCommand{program: "owned-fixture", args: []string{"synthetic-store-cancellation"}}
	type outcome struct {
		result agentreminders.DeliveryResult
		inv    notificationInvocation
		id     string
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		var inv notificationInvocation
		var id string
		result, err := store.DeliverDueContext(ctx, now.Add(time.Hour), func(agentreminders.Reminder) string { return "" }, func(r agentreminders.Reminder) error {
			id = r.ID
			var err error
			inv, err = transport.invoke(ctx, spec)
			return err
		})
		done <- outcome{result, inv, id, err}
	}()
	waited := false
	defer func() {
		cancel()
		f.release()
		if !waited {
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Error("combined owned child cleanup did not join")
			}
		}
	}()
	type readiness struct {
		receipt ownedNotificationFixtureReceipt
		err     error
	}
	ready := make(chan readiness, 1)
	go func() { r, err := f.receipt(); ready <- readiness{r, err} }()
	var receipt ownedNotificationFixtureReceipt
	select {
	case r := <-ready:
		if r.err != nil {
			t.Fatal(r.err)
		}
		receipt = r.receipt
	case out := <-done:
		waited = true
		t.Fatalf("combined child not ready: %+v", out)
	case <-time.After(10 * time.Second):
		t.Fatal("combined readiness watchdog expired")
	}
	if receipt.PID == 0 || !reflect.DeepEqual(receipt.Args, spec.args) {
		t.Fatal("combined child treatment not delivered")
	}
	cancel()
	prompt := true
	var out outcome
	select {
	case out = <-done:
		waited = true
	case <-time.After(10 * time.Second):
		prompt = false
		f.release()
		select {
		case out = <-done:
			waited = true
		case <-time.After(10 * time.Second):
			t.Fatal("combined child release did not join")
		}
	}
	if !prompt {
		t.Error("new-feature transport/store shutdown required fixture release")
	}
	if out.inv.Starts != 1 || out.inv.Waits != 1 || out.inv.PID != receipt.PID || out.inv.AdapterAccepted || !errors.Is(out.err, context.Canceled) {
		t.Fatalf("combined interrupted invocation was not joined/unknown: %+v", out)
	}
	if out.result.Attempted != 1 || out.result.Delivered != 0 || out.result.Failed != 0 {
		t.Fatalf("combined interruption fabricated result: %+v", out.result)
	}
	rows, err := agentreminders.New(path).List()
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]int{}
	for _, r := range rows {
		states[r.State]++
		if r.ID == out.id && (r.State != agentreminders.Claimed || r.CompletedAt != nil) {
			t.Fatal("started child record did not remain unknown")
		}
	}
	if states[agentreminders.Claimed] != 1 || states[agentreminders.Pending] != 1 || len(states) != 2 {
		t.Fatalf("combined unknown/pending states=%v", states)
	}
	replayCalls := 0
	if _, err := agentreminders.New(path).DeliverDue(now.Add(2*time.Hour), func(agentreminders.Reminder) string { return "" }, func(r agentreminders.Reminder) error {
		replayCalls++
		if r.ID == out.id {
			t.Error("started unknown child replayed after reopen")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if replayCalls != 1 {
		t.Fatalf("reopen calls=%d want pending second only", replayCalls)
	}
	t.Logf("OWNED_NOTIFICATION_STORE pid=%d starts=%d waits=%d unknown=1 pending=1 replay_unknown=0 fixture_release_required=%t", receipt.PID, out.inv.Starts, out.inv.Waits, !prompt)
}
