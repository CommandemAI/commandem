package agenttransport

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestTwoFixturesCorrelationAndErrors(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			f := startFixture(t, p, context.Background(), Limits{}, "normal")
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			var wg sync.WaitGroup
			for _, label := range []string{"first", "second"} {
				wg.Add(1)
				go func(label string) {
					defer wg.Done()
					params := json.RawMessage(`{"label":"` + label + `","unicode":"☃"}`)
					result, err := f.conn.Call(ctx, "fixture/order", params)
					if err != nil || string(result) != string(params) {
						t.Errorf("correlation label=%s result=%s error=%v", label, result, err)
					}
				}(label)
			}
			wg.Wait()
			if _, err := f.conn.Call(ctx, "fixture/duplicate", json.RawMessage(`{}`)); err != nil {
				t.Fatal(err)
			}
			if _, err := f.conn.Call(ctx, "fixture/echo", json.RawMessage(`{"afterDuplicate":true}`)); err != nil {
				t.Fatal("duplicate response ended healthy connection", err)
			}
			result, err := f.conn.Call(ctx, "fixture/error", json.RawMessage(`{}`))
			var rpc *RPCError
			if len(result) != 0 || !errors.As(err, &rpc) || rpc.Code != -32001 || rpc.Message != "synthetic rejection" {
				t.Fatalf("peer error became success: result=%s error=%v", result, err)
			}
			if strings.Contains(err.Error(), "synthetic rejection") {
				t.Fatal("peer message implicitly exposed")
			}
			if err := f.conn.Notify(ctx, "fixture/notify", json.RawMessage(`{"notice":true}`)); err != nil {
				t.Fatal(err)
			}
			records := awaitFixture(t, f, func(r []fixtureRecord) bool { return hasFixtureMethod(r, "recv", "fixture/notify") })
			var orderResults []string
			for _, r := range records {
				if r.Direction != "send" {
					continue
				}
				var v struct {
					Result struct {
						Label string `json:"label"`
					} `json:"result"`
				}
				_ = json.Unmarshal(r.Wire, &v)
				if v.Result.Label != "" {
					orderResults = append(orderResults, v.Result.Label)
				}
			}
			if len(orderResults) != 2 || orderResults[0] == orderResults[1] {
				t.Fatal("out-of-order treatment not recorded")
			}
			var receivedOrder []string
			for _, r := range records {
				var v struct {
					Method string `json:"method"`
					Params struct {
						Label string `json:"label"`
					} `json:"params"`
				}
				_ = json.Unmarshal(r.Wire, &v)
				if r.Direction == "recv" && v.Method == "fixture/order" {
					receivedOrder = append(receivedOrder, v.Params.Label)
				}
			}
			if len(receivedOrder) != 2 || receivedOrder[0] != orderResults[1] || receivedOrder[1] != orderResults[0] {
				t.Fatal("peer did not actually reverse received request order")
			}
		})
	}
}

func TestTwoFixturesBidirectionalReplies(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			f := startFixture(t, p, context.Background(), Limits{}, "normal")
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			completed := make(chan error, 1)
			go func() {
				result, err := f.conn.Call(ctx, "fixture/peer", json.RawMessage(`{}`))
				if err == nil && string(result) != `{"receivedReplies":2}` {
					err = errors.New("peer callback receipt result mismatch")
				}
				completed <- err
			}()
			var requests []Message
			for i := 0; i < 3; i++ {
				select {
				case m := <-f.conn.Incoming():
					if m.Method == "fixture/update" {
						if err := f.conn.Respond(ctx, m, nil, nil); !errors.Is(err, ErrReply) {
							t.Fatal("notification acquired response identity")
						}
					} else {
						requests = append(requests, m)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			if len(requests) != 2 || string(requests[0].ID) != "9007199254740993" || string(requests[1].ID) != `"peer-☃"` {
				t.Fatal("integer/string peer IDs lost")
			}
			// Mutation cannot change the transport's copied original ID.
			requests[0].ID[0] = '8'
			requests[1].ID = json.RawMessage(`"changed"`)
			if err := f.conn.Respond(ctx, requests[0], json.RawMessage(`{"accepted":true}`), nil); err != nil {
				t.Fatal(err)
			}
			if err := f.conn.Respond(ctx, requests[0], nil, nil); !errors.Is(err, ErrReply) {
				t.Fatal("request replied twice", err)
			}
			if err := f.conn.Respond(ctx, requests[1], nil, &RPCError{Code: -32002, Message: "synthetic client denial"}); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-completed:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			records := awaitFixture(t, f, func(r []fixtureRecord) bool {
				for _, v := range r {
					if v.Direction == "send" && strings.Contains(string(v.Wire), "receivedReplies") {
						return true
					}
				}
				return false
			})
			var replyIDs []string
			for _, r := range records {
				var e map[string]json.RawMessage
				if r.Direction == "recv" && json.Unmarshal(r.Wire, &e) == nil && e["method"] == nil {
					replyIDs = append(replyIDs, string(e["id"]))
				}
			}
			if strings.Join(replyIDs, ",") != `9007199254740993,"peer-☃"` {
				t.Fatal("original IDs did not actually reach peer", replyIDs)
			}
		})
	}
}

// This exact assertion is the correlation omission control: replacing the
// unknown-ID error by a silent return must fail for both actual wire peers.
func TestTwoFixturesUnknownResponseIDRefuses(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			f := startFixture(t, p, context.Background(), Limits{}, "normal")
			ctx, cancel := context.WithTimeout(context.Background(), 750*time.Millisecond)
			defer cancel()
			result, err := f.conn.Call(ctx, "fixture/foreign", json.RawMessage(`{}`))
			if len(result) != 0 || !errors.Is(err, ErrCorrelation) {
				t.Fatalf("foreign response did not fail correlation: result=%s error=%v", result, err)
			}
			awaitDone(t, f.conn)
			if !errors.Is(f.conn.Err(), ErrCorrelation) {
				t.Fatal("terminal correlation cause lost", f.conn.Err())
			}
			records := readFixtureRecords(t, f.log)
			if !hasFixtureMethod(records, "recv", "fixture/foreign") {
				t.Fatal("foreign-response treatment request was never delivered")
			}
		})
	}
}

// The utf8 case is the compiled byte-UTF8 omission control. It exercises an
// invalid byte in the actual peer's response, not only an in-memory parser.
func TestTwoFixturesBadFramesRefuse(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			for _, kind := range []string{"utf8", "malformed", "oversize", "empty", "partial", "both", "duplicate-key"} {
				t.Run(kind, func(t *testing.T) {
					f := startFixture(t, p, context.Background(), Limits{MaxFrameBytes: 1024}, "normal")
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					defer cancel()
					result, err := f.conn.Call(ctx, "fixture/badframe", json.RawMessage(`{"kind":"`+kind+`"}`))
					want := ErrFrame
					if kind == "oversize" {
						want = ErrFrameLimit
					}
					if len(result) != 0 || !errors.Is(err, want) {
						t.Fatalf("badframe %s became success/different outcome: result=%s error=%v", kind, result, err)
					}
					awaitDone(t, f.conn)
					records := readFixtureRecords(t, f.log)
					if !hasFixtureMethod(records, "recv", "fixture/badframe") {
						t.Fatal("badframe treatment request was never delivered")
					}
					attempted := false
					for _, r := range records {
						attempted = attempted || r.Direction == "send_attempt"
					}
					if !attempted {
						t.Fatal("peer never attempted the badframe response")
					}
				})
			}
		})
	}
}

// Dropping the child-error join is the compiled child-failure omission control.
// The same direct-child fixture must be reaped at exact exit status 42.
func TestTwoFixturesChildFailureRefuses(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			f := startFixture(t, p, context.Background(), Limits{}, "normal")
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			result, err := f.conn.Call(ctx, "fixture/exit", json.RawMessage(`{}`))
			if len(result) != 0 || err == nil {
				t.Fatal("failed child became successful empty output")
			}
			awaitDone(t, f.conn)
			var exit *exec.ExitError
			if !errors.Is(f.conn.Err(), ErrChildExit) || !errors.As(f.conn.Err(), &exit) || exit.ExitCode() != 42 {
				t.Fatalf("child failure/status not retained: %v", f.conn.Err())
			}
			if !hasFixtureMethod(readFixtureRecords(t, f.log), "recv", "fixture/exit") {
				t.Fatal("child-failure treatment request was never delivered")
			}
		})
	}
}

func TestTwoFixturesLocalCancellationAllowsLateResponse(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			f := startFixture(t, p, context.Background(), Limits{MaxPending: 1}, "normal")
			ctx, cancel := context.WithCancel(context.Background())
			result := make(chan error, 1)
			go func() { _, err := f.conn.Call(ctx, "fixture/late", json.RawMessage(`{}`)); result <- err }()
			awaitFixture(t, f, func(r []fixtureRecord) bool { return hasFixtureMethod(r, "recv", "fixture/late") })
			if _, err := f.conn.Call(context.Background(), "fixture/echo", json.RawMessage(`{}`)); !errors.Is(err, ErrLimit) {
				t.Fatal("pending request cap did not refuse", err)
			}
			cancel()
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("local canceled waiter did not return")
			}
			f.conn.mu.Lock()
			pending := len(f.conn.pending)
			f.conn.mu.Unlock()
			if pending != 0 {
				t.Fatal("canceled waiter retained")
			}
			callCtx, done := context.WithTimeout(context.Background(), time.Second)
			defer done()
			if value, err := f.conn.Call(callCtx, "fixture/echo", json.RawMessage(`{"stillAlive":true}`)); err != nil || string(value) != `{"stillAlive":true}` {
				t.Fatalf("late response stole new correlation: %s %v", value, err)
			}
			awaitFixture(t, f, func(r []fixtureRecord) bool {
				for _, v := range r {
					if v.Direction == "send" && strings.Contains(string(v.Wire), `"late":true`) {
						return true
					}
				}
				return false
			})
			select {
			case <-f.conn.Done():
				t.Fatal("local cancellation killed connection")
			default:
			}
		})
	}
}

func TestTwoFixturesQueueAndPeerLimits(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			for _, tc := range []struct {
				name, method string
				limits       Limits
				want         error
			}{
				{"incoming", "fixture/flood", Limits{MaxIncoming: 1}, ErrLimit},
				{"peer-pending", "fixture/peer", Limits{MaxPending: 1}, ErrLimit},
				{"peer-duplicate", "fixture/peerduplicate", Limits{}, ErrReply},
			} {
				t.Run(tc.name, func(t *testing.T) {
					f := startFixture(t, p, context.Background(), tc.limits, "normal")
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					defer cancel()
					if _, err := f.conn.Call(ctx, tc.method, json.RawMessage(`{}`)); !errors.Is(err, tc.want) {
						t.Fatalf("limit did not refuse: %v", err)
					}
					awaitDone(t, f.conn)
					if !hasFixtureMethod(readFixtureRecords(t, f.log), "recv", tc.method) {
						t.Fatal("queue-limit treatment not delivered")
					}
				})
			}
		})
	}
}

func TestTwoFixturesParentCancellationClosesBlockedWriter(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := startFixture(t, p, parent, Limits{MaxFrameBytes: hardFrameBytes, MaxQueuedWrites: 1}, "no-read")
			awaitFixture(t, f, func(r []fixtureRecord) bool { return len(r) > 0 && r[0].Mode == "no-read" })
			first := make(chan error, 1)
			go func() {
				_, err := f.conn.Call(context.Background(), "fixture/echo", json.RawMessage(`{"large":"`+strings.Repeat("x", 512*1024)+`"}`))
				first <- err
			}()
			awaitCondition(t, func() bool {
				f.conn.mu.Lock()
				defer f.conn.mu.Unlock()
				return len(f.conn.pending) == 1 && f.conn.writingBytes > 512*1024
			})
			second := make(chan error, 1)
			go func() { second <- f.conn.Notify(context.Background(), "fixture/notify", json.RawMessage(`{}`)) }()
			awaitCondition(t, func() bool { return len(f.conn.writes) == 1 })
			if err := f.conn.Notify(context.Background(), "fixture/notify", json.RawMessage(`{}`)); !errors.Is(err, ErrLimit) {
				t.Fatal("write queue did not refuse", err)
			}
			cancel()
			awaitDone(t, f.conn)
			for _, waiter := range []chan error{first, second} {
				select {
				case err := <-waiter:
					if !errors.Is(err, context.Canceled) {
						t.Fatal("blocked waiter lost cancellation cause", err)
					}
				case <-time.After(time.Second):
					t.Fatal("blocked writer waiter leaked")
				}
			}
			if !errors.Is(f.conn.Err(), context.Canceled) {
				t.Fatal("parent cancellation cause lost", f.conn.Err())
			}
		})
	}
}

func TestTwoFixturesTerminalOnce(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := startFixture(t, p, ctx, Limits{}, "normal")
			awaitFixture(t, f, func(r []fixtureRecord) bool { return len(r) > 0 })
			var wg sync.WaitGroup
			for i := 0; i < 4; i++ {
				wg.Add(1)
				go func() { defer wg.Done(); _ = f.conn.Close() }()
			}
			cancel()
			awaitDone(t, f.conn)
			wg.Wait()
			before := f.conn.Err()
			if before == nil {
				t.Fatal("no terminal cause")
			}
			_ = f.conn.Close()
			if f.conn.Err() != before {
				t.Fatal("terminal cause changed")
			}
			if _, err := f.conn.Call(context.Background(), "fixture/echo", json.RawMessage(`{}`)); err == nil {
				t.Fatal("closed connection admitted call")
			}
			if err := f.conn.Respond(context.Background(), Message{}, nil, nil); err == nil {
				t.Fatal("closed connection admitted response")
			}
		})
	}
}

type gatedWriter struct{ gate <-chan struct{} }

func (w gatedWriter) Write(p []byte) (int, error) { <-w.gate; return len(p), nil }

func TestCommandAndLimitsRefuseBeforeLaunch(t *testing.T) {
	p := fixturePins[0]
	for _, name := range []string{"relative-path", "missing-cwd", "relative-cwd", "stdin-owned", "stdout-owned", "stderr-copy", "external-cancel", "negative-cap", "large-cap"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command(p.binary, filepath.Join(dir, "wire.jsonl"), "normal")
			cmd.Dir = dir
			cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir}
			limits := Limits{}
			want := ErrCommand
			gate := make(chan struct{})
			defer close(gate)
			switch name {
			case "relative-path":
				cmd.Path = "vendor-must-never-be-found"
			case "missing-cwd":
				cmd.Dir = ""
			case "relative-cwd":
				cmd.Dir = "."
			case "stdin-owned":
				cmd.Stdin = strings.NewReader("")
			case "stdout-owned":
				cmd.Stdout = io.Discard
			case "stderr-copy":
				cmd.Stderr = gatedWriter{gate}
			case "external-cancel":
				cmd.Cancel = func() error { return nil }
			case "negative-cap":
				limits.MaxPending = -1
				want = ErrLimit
			case "large-cap":
				limits.MaxFrameBytes = hardFrameBytes + 1
				want = ErrLimit
			}
			c, err := Start(context.Background(), cmd, limits)
			if c != nil {
				_ = c.Close()
			}
			if !errors.Is(err, want) || cmd.Process != nil {
				t.Fatalf("unsafe command/limit launched: process=%v error=%v", cmd.Process, err)
			}
		})
	}
}

func TestIssuedIDsDoNotCorrelateForeignTypesOrFutureIDs(t *testing.T) {
	c := &Conn{pending: map[string]chan response{}, nextID: 2}
	for _, id := range []string{`"transport-1"`, `"transport-2"`} {
		if err := c.deliverResponse(Frame{ID: json.RawMessage(id), Result: json.RawMessage("null")}); err != nil {
			t.Fatal("bounded issued stale ID refused", err)
		}
	}
	for _, id := range []string{`"transport-3"`, `"transport-01"`, `1`, `null`, `"other"`} {
		if err := c.deliverResponse(Frame{ID: json.RawMessage(id), Result: json.RawMessage("null")}); !errors.Is(err, ErrCorrelation) {
			t.Fatal("foreign/future ID accepted", id, err)
		}
	}
	waiter := make(chan response, 1)
	c.pending["s:transport-2"] = waiter
	for i := 0; i < 2; i++ {
		if err := c.deliverResponse(Frame{ID: json.RawMessage(`"transport-2"`), Result: json.RawMessage("null")}); err != nil {
			t.Fatal(err)
		}
	}
	if len(waiter) != 1 {
		t.Fatal("call terminal delivered more than once")
	}
}

func TestOldPeerTokenCannotReplyAfterWireIDReuse(t *testing.T) {
	c := &Conn{peer: make(map[uint64]peerRequest), peerIDs: make(map[string]uint64), incoming: make(chan Message, 2), limits: Limits{MaxPending: 2}}
	f := Frame{ID: json.RawMessage(`"reused"`), Method: "fixture/client", Params: json.RawMessage(`{}`)}
	if err := c.deliverIncoming(f); err != nil {
		t.Fatal(err)
	}
	old := <-c.Incoming()
	c.mu.Lock()
	delete(c.peer, old.token)
	delete(c.peerIDs, "s:reused")
	c.mu.Unlock()
	if err := c.deliverIncoming(f); err != nil {
		t.Fatal(err)
	}
	current := <-c.Incoming()
	if old.token == current.token {
		t.Fatal("peer token reused")
	}
	if err := c.Respond(context.Background(), old, nil, nil); !errors.Is(err, ErrReply) {
		t.Fatal("old request replied to reused wire ID", err)
	}
	other := &Conn{peer: map[uint64]peerRequest{current.token: {key: "s:reused", id: f.ID}}}
	if err := other.Respond(context.Background(), current, nil, nil); !errors.Is(err, ErrReply) {
		t.Fatal("cross-connection request accepted", err)
	}
}

func awaitCondition(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("bounded transport condition not reached")
}

func TestCallReplyDuringWriterShutdown(t *testing.T) {
	for _, written := range []bool{true, false} {
		name := "unwritten"
		if written {
			name = "written"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := &Conn{
					limits: Limits{MaxPending: 1, MaxFrameBytes: 4096},
					writes: make(chan writeJob, 1), pending: make(map[string]chan response),
					stopping: make(chan struct{}), writeDone: make(chan struct{}),
				}
				outcome := make(chan response, 1)
				go func() {
					result, err := c.Call(context.Background(), "fixture/test", nil)
					outcome <- response{result: result, err: err}
				}()
				job := <-c.writes
				var request Frame
				if err := json.Unmarshal(job.raw, &request); err != nil {
					t.Fatal(err)
				}
				if err := c.deliverResponse(Frame{ID: request.ID, Result: json.RawMessage("true")}); err != nil {
					t.Fatal(err)
				}
				c.mu.Lock()
				c.cause = ErrDisconnected
				close(c.stopping)
				c.mu.Unlock()
				synctest.Wait()
				if written {
					job.ack <- nil
				}
				close(c.writeDone)
				got := <-outcome
				if written {
					if got.err != nil || string(got.result) != "true" {
						t.Fatalf("expected accepted response after full write, got %s, %v", got.result, got.err)
					}
				} else if len(got.result) != 0 || !errors.Is(got.err, ErrDisconnected) {
					t.Fatalf("expected disconnect without full write, got %s, %v", got.result, got.err)
				}
			})
		})
	}
}

func TestTwoFixturesReplySurvivesChildExit(t *testing.T) {
	for _, p := range fixturePins {
		t.Run(p.name, func(t *testing.T) {
			f := startFixture(t, p, context.Background(), Limits{}, "normal")
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			const method = "fixture/reply-and-exit"
			params := json.RawMessage(`{"reply":"before exit"}`)
			reply, err := f.conn.Call(ctx, method, params)
			if err != nil || string(reply) != string(params) {
				t.Fatalf("expected final reply %s, got %s, %v", params, reply, err)
			}
			awaitDone(t, f.conn)
			var exit *exec.ExitError
			if err := f.conn.Err(); !errors.Is(err, ErrChildExit) || !errors.As(err, &exit) || exit.ExitCode() != 42 {
				t.Fatalf("expected subsequent child exit 42, got %v", err)
			}
			if !hasFixtureMethod(readFixtureRecords(t, f.log), "recv", method) {
				t.Fatal("final request was never delivered")
			}
		})
	}
}

func TestWriterSkipsQueuedFramesAfterTerminalPublication(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()

	// Keep stdin open to model the window after publication and before
	// stop closes the pipe. Both select arms are ready on every attempt.
	for range 64 {
		c := &Conn{
			stdin: writer, writes: make(chan writeJob, 1), cause: ErrDisconnected,
			stopping: make(chan struct{}), writeDone: make(chan struct{}),
		}
		ack := make(chan error, 1)
		c.writes <- writeJob{ctx: context.Background(), raw: []byte("queued\n"), ack: ack}
		close(c.stopping)
		c.wg.Add(1)
		c.writeLoop()
		if len(ack) != 0 {
			t.Fatal("writer attempted a queued frame after terminal publication")
		}
	}
}
