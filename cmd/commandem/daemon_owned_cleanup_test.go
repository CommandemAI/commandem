package main

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentreminders"
	"golang.org/x/sync/errgroup"
)

type daemonOwnedInvocation struct {
	inv notificationInvocation
	err error
}

type daemonOwnedHarness struct {
	f      *ownedNotificationChildFixture
	ctx    context.Context
	cancel context.CancelFunc
	store  *agentreminders.Store
	now    time.Time
	ready  chan struct {
		child ownedNotificationFixtureReceipt
		err   error
	}
	invoked    chan daemonOwnedInvocation
	joined     chan struct{}
	readerDone chan struct{}
	child      ownedNotificationFixtureReceipt
	spec       desktopNotificationCommand
}

func newDaemonOwnedHarness(t *testing.T, mode string, count int) *daemonOwnedHarness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	h := &daemonOwnedHarness{f: newOwnedNotificationChildFixture(t, mode), ctx: ctx, cancel: cancel,
		store: agentreminders.New(filepath.Join(t.TempDir(), "reminders.json")), now: time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC),
		ready: make(chan struct {
			child ownedNotificationFixtureReceipt
			err   error
		}, 1),
		invoked: make(chan daemonOwnedInvocation, count), joined: make(chan struct{}), readerDone: make(chan struct{}),
		spec: desktopNotificationCommand{program: "owned-fixture", args: []string{"synthetic-daemon-cleanup"}}}
	for i := 0; i < count; i++ {
		if _, err := h.store.Add(agentreminders.Reminder{Project: "Fixture", ProjectRoot: t.TempDir(), Owner: "fixture-agent", Text: "synthetic startup cleanup", DueAt: h.now.Add(time.Minute)}, h.now); err != nil {
			cancel()
			t.Fatal(err)
		}
	}
	return h
}

func (h *daemonOwnedHarness) start(g *errgroup.Group, ctx context.Context) {
	go func() {
		defer close(h.readerDone)
		r, err := h.f.receipt()
		h.ready <- struct {
			child ownedNotificationFixtureReceipt
			err   error
		}{r, err}
	}()
	g.Go(func() error {
		defer close(h.joined)
		transport := ownedNotificationTransport{resolve: func(string) (string, error) { return os.Args[0], nil }, prepare: h.f.prepare}
		runOwnedReminderWatcher(ctx, time.Hour, h.store, func(agentreminders.Reminder) string { return "" }, func(string, string) error {
			inv, err := transport.invoke(ctx, h.spec)
			h.invoked <- daemonOwnedInvocation{inv, err}
			return err
		}, func() time.Time { return h.now.Add(time.Hour) })
		return nil
	})
}

func (h *daemonOwnedHarness) waitReady(t *testing.T) {
	t.Helper()
	select {
	case r := <-h.ready:
		if r.err != nil || r.child.PID == 0 || !reflect.DeepEqual(r.child.Args, h.spec.args) {
			t.Fatalf("INVALID startup readiness: %+v %v", r.child, r.err)
		}
		h.child = r.child
	case <-time.After(15 * time.Second):
		t.Fatal("INVALID startup readiness watchdog")
	}
}

func (h *daemonOwnedHarness) cleanup(t *testing.T) {
	t.Helper()
	h.cancel()
	select {
	case <-h.joined:
	case <-time.After(15 * time.Second):
		h.f.release()
		t.Error("INVALID startup cleanup required safety release")
		select {
		case <-h.joined:
		case <-time.After(15 * time.Second):
			t.Error("INVALID startup cleanup did not join")
		}
	}
	h.f.release()
	_ = h.f.readyR.Close()
	select {
	case <-h.readerDone:
	case <-time.After(15 * time.Second):
		t.Error("INVALID readiness reader did not join")
	}
}

func (h *daemonOwnedHarness) assertInterruptedChildAndPendingTail(t *testing.T) {
	t.Helper()
	select {
	case out := <-h.invoked:
		if out.inv.PID != h.child.PID || out.inv.Starts != 1 || out.inv.Waits != 1 || out.inv.AdapterAccepted || !errors.Is(out.err, agentreminders.ErrNotificationOutcomeUnknown) {
			t.Errorf("exact interrupted child mismatch: %+v %v", out.inv, out.err)
		}
		t.Logf("DAEMON_OWNED_CHILD pid=%d starts=%d waits=%d accepted=%t display=UNOBSERVED", out.inv.PID, out.inv.Starts, out.inv.Waits, out.inv.AdapterAccepted)
	default:
		t.Fatal("owned watcher joined without invocation receipt")
	}
	rows, err := h.store.List()
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]int{}
	for _, r := range rows {
		states[r.State]++
	}
	if len(rows) != 2 || states[agentreminders.Claimed] != 1 || states[agentreminders.Pending] != 1 || len(states) != 2 {
		t.Errorf("interrupted state/pending tail changed: %v", states)
	}
}

// This deliberately observes the extracted helper BEFORE cmdDaemon's deferred
// cancellation, not an actual daemon invocation or an observed os.Executable error.
func TestDaemonOwnedCleanupLateInitializerReturnJoins(t *testing.T) {
	h := newDaemonOwnedHarness(t, "block", 2)
	defer h.cleanup(t)
	code := runDaemonSubsystems(h.ctx, func(g *errgroup.Group, ctx context.Context) int { h.start(g, ctx); h.waitReady(t); return 37 })
	if code != 37 || h.ctx.Err() != nil {
		t.Fatalf("initializer result or original parent changed: %d %v", code, h.ctx.Err())
	}
	select {
	case <-h.joined:
		t.Logf("DAEMON_STARTUP helper_return_joined=true parent_live=true child_pid=%d", h.child.PID)
	default:
		t.Error("daemon lifecycle helper returned before owned watcher join on injected late initializer failure")
		t.Logf("DAEMON_STARTUP helper_return_joined=false parent_live=true child_pid=%d", h.child.PID)
	}
	h.cleanup(t)
	h.assertInterruptedChildAndPendingTail(t)
}

func TestDaemonOwnedCleanupNormalParentCancellation(t *testing.T) {
	h := newDaemonOwnedHarness(t, "block", 2)
	defer h.cleanup(t)
	code := runDaemonSubsystems(h.ctx, func(g *errgroup.Group, ctx context.Context) int {
		h.start(g, ctx)
		h.waitReady(t)
		h.cancel()
		return 0
	})
	if code != 0 {
		t.Fatalf("normal cancellation changed code: %d", code)
	}
	select {
	case <-h.joined:
	default:
		t.Fatal("normal cancellation returned without watcher join")
	}
	h.assertInterruptedChildAndPendingTail(t)
}

func TestDaemonOwnedCleanupCancelledBeforeStart(t *testing.T) {
	h := newDaemonOwnedHarness(t, "block", 2)
	defer h.cleanup(t)
	h.cancel()
	code := runDaemonSubsystems(h.ctx, func(g *errgroup.Group, ctx context.Context) int { h.start(g, ctx); return 0 })
	if code != 0 {
		t.Fatalf("pre-cancel code changed: %d", code)
	}
	select {
	case out := <-h.invoked:
		t.Fatalf("pre-cancel admitted sender: %+v", out)
	default:
	}
	rows, err := h.store.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.State != agentreminders.Pending {
			t.Errorf("pre-cancel changed pending state: %s", r.State)
		}
	}
}

func TestDaemonOwnedCleanupHealthyChild(t *testing.T) {
	h := newDaemonOwnedHarness(t, "accept", 1)
	defer h.cleanup(t)
	var out daemonOwnedInvocation
	code := runDaemonSubsystems(h.ctx, func(g *errgroup.Group, ctx context.Context) int {
		h.start(g, ctx)
		h.waitReady(t)
		select {
		case out = <-h.invoked:
		case <-time.After(15 * time.Second):
			t.Fatal("INVALID healthy completion watchdog")
		}
		h.cancel()
		return 0
	})
	if code != 0 || out.err != nil || out.inv.PID != h.child.PID || out.inv.Starts != 1 || out.inv.Waits != 1 || !out.inv.AdapterAccepted {
		t.Fatalf("healthy adapter changed: %d %+v %v", code, out.inv, out.err)
	}
	rows, err := h.store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].State != agentreminders.Delivered {
		t.Fatalf("healthy bookkeeping changed: %+v", rows)
	}
	t.Logf("DAEMON_HEALTHY adapter_accepted=true display=UNOBSERVED child_pid=%d", h.child.PID)
}

func TestDaemonOwnedCleanupProductionWiring(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "daemon.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	wired := false
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "cmdDaemon" {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			r, ok := n.(*ast.ReturnStmt)
			if !ok || len(r.Results) != 1 {
				return true
			}
			call, ok := r.Results[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			id, ok := call.Fun.(*ast.Ident)
			if !ok || id.Name != "runDaemonSubsystems" {
				return true
			}
			if len(call.Args) != 2 {
				t.Fatal("production lifecycle arity changed")
			}
			initializer, ok := call.Args[1].(*ast.FuncLit)
			if !ok {
				t.Fatal("actual daemon initializer not passed directly")
			}
			found := map[string]bool{}
			ast.Inspect(initializer.Body, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch x := c.Fun.(type) {
				case *ast.Ident:
					found[x.Name] = true
				case *ast.SelectorExpr:
					if p, ok := x.X.(*ast.Ident); ok {
						found[p.Name+"."+x.Sel.Name] = true
					}
				}
				return true
			})
			for _, name := range []string{"runOwnedReminderWatcher", "ownedReminderNotificationSender", "runNotifyWatcherGated", "os.Executable", "buildWebServer"} {
				if !found[name] {
					t.Errorf("actual initializer missing %s", name)
				}
			}
			wired = true
			return true
		})
	}
	if !wired {
		t.Fatal("cmdDaemon does not return actual shared lifecycle helper")
	}
}
