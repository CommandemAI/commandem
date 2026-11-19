package capbroker

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
)

func diagnosticBroker(t *testing.T) *Broker {
	t.Helper()
	isolate(t)
	b, err := NewWithDiagnostics(testRunID(t, "diagnostic"), "P", t.TempDir(), nil, os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return b
}

func awaitDiagnostic(t *testing.T, b *Broker, matches func(RequestProgress) bool) RequestProgress {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, p := range b.RequestDiagnostics().Requests {
			if matches(p) {
				return p
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("diagnostic stage not observed: %+v", b.RequestDiagnostics())
	return RequestProgress{}
}

func TestRequestDiagnosticsDefaultDisabled(t *testing.T) {
	isolate(t)
	b, err := New(testRunID(t, "disabled"), "P", t.TempDir(), nil, os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s := b.RequestDiagnostics()
	if s.Schema != 1 || s.Enabled || len(s.Requests) != 0 {
		t.Fatalf("default collector enabled: %+v", s)
	}
}

func TestRequestDiagnosticsDecodeTimeoutShowsActiveStage(t *testing.T) {
	b := diagnosticBroker(t)
	c, err := net.Dial("unix", b.sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p := awaitDiagnostic(t, b, func(p RequestProgress) bool { return p.Stage == "decode" && !p.Finished })
	// No request sent: a client-side short timeout must leave the server's
	// in-flight decode visible, without changing its 15-second deadline.
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
	_, err = c.Read(make([]byte, 1))
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("control did not time out: %v", err)
	}
	active := awaitDiagnostic(t, b, func(q RequestProgress) bool { return q.Sequence == p.Sequence && q.Stage == "decode" && !q.Finished })
	if active.StageMicros < p.StageMicros || active.ElapsedMicros < active.StageMicros {
		t.Fatalf("active durations invalid: %+v -> %+v", p, active)
	}
	_ = c.Close()
	awaitDiagnostic(t, b, func(q RequestProgress) bool { return q.Sequence == p.Sequence && q.Finished && q.IOStatus == "closed" })
}

func TestRequestDiagnosticsTimedOutDecisionShowsActionWithoutBypass(t *testing.T) {
	b := diagnosticBroker(t)
	p, err := b.publishPending([]string{"git", "push", "origin", "main"}, b.now())
	if err != nil {
		t.Fatal(err)
	}
	e, ok, err := approvals.Get(p.ID)
	if err != nil || !ok {
		t.Fatalf("pending fixture missing: %v", err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	b.authorize = func(Card) (*Grant, error) {
		close(entered)
		<-release
		return nil, errors.New("sensitive-value-do-not-export")
	}
	c, err := net.Dial("unix", b.sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(time.Second))
	if err := json.NewEncoder(c).Encode(request{Type: "decision", ID: p.ID, Decision: "allow", Nonce: e.Nonce}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatalf("controlled ceremony never entered: %+v", b.RequestDiagnostics())
	}
	var ack map[string]any
	err = json.NewDecoder(c).Decode(&ack)
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("blocked action should time out: %v", err)
	}
	active := awaitDiagnostic(t, b, func(q RequestProgress) bool { return q.Stage == "action" && !q.Finished })
	b.mu.Lock()
	grants := len(b.grants)
	b.mu.Unlock()
	if grants != 0 {
		t.Fatal("blocked ceremony minted authority")
	}
	once.Do(func() { close(release) })
	awaitDiagnostic(t, b, func(q RequestProgress) bool { return q.Sequence == active.Sequence && q.Finished })
	data, _ := json.Marshal(b.RequestDiagnostics())
	for _, forbidden := range []string{"sensitive-value-do-not-export", p.ID, e.Nonce, b.token, b.sock, "origin", "touchid"} {
		if bytes.Contains(data, []byte(forbidden)) {
			t.Fatalf("content entered diagnostic: %s", data)
		}
	}
}

type failingDiagnosticWriter struct{ seen []byte }

type diagnosticTimeout struct{}

func (diagnosticTimeout) Error() string   { return "sensitive-value-do-not-export" }
func (diagnosticTimeout) Timeout() bool   { return true }
func (diagnosticTimeout) Temporary() bool { return true }

func TestRequestDiagnosticsIOClassesAreClosedAndFirstFailureWins(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{io.EOF, "closed"}, {net.ErrClosed, "closed"}, {io.ErrClosedPipe, "closed"},
		{diagnosticTimeout{}, "timeout"}, {errors.New("sensitive-value-do-not-export"), "other"},
	} {
		d := &requestDiagnostics{}
		p := d.begin()
		p.completeStage("decode", time.Now(), tc.err)
		p.completeStage("write", time.Now(), errors.New("later-error-must-not-replace"))
		p.finish()
		s := (&Broker{diagnostics: d}).RequestDiagnostics()
		if s.Requests[0].IOStatus != tc.want {
			t.Fatalf("classification changed: %+v", s)
		}
		data, _ := json.Marshal(s)
		if bytes.Contains(data, []byte("do-not-export")) || bytes.Contains(data, []byte("later-error")) {
			t.Fatal("raw error leaked")
		}
	}
}

func (w *failingDiagnosticWriter) Write(p []byte) (int, error) {
	w.seen = append(w.seen, p...)
	return 2, errors.New("sensitive-value-do-not-export")
}

func TestRequestDiagnosticsWriterPreservesBytesAndError(t *testing.T) {
	d := &requestDiagnostics{}
	p := d.begin()
	p.stage("action")
	dst := &failingDiagnosticWriter{}
	payload := []byte("sensitive-value-do-not-export")
	n, err := (progressWriter{dst: dst, progress: p}).Write(payload)
	p.finish()
	if n != 2 || err == nil || !bytes.Equal(dst.seen, payload) {
		t.Fatalf("writer changed transport result: %d, %v", n, err)
	}
	b := &Broker{diagnostics: d}
	s := b.RequestDiagnostics()
	if s.Requests[0].Stage != "action" || s.Requests[0].WriteCalls != 1 || s.Requests[0].IOStatus != "other" || !s.Requests[0].Finished {
		t.Fatalf("failed write not retained: %+v", s)
	}
	data, _ := json.Marshal(s)
	if bytes.Contains(data, payload) {
		t.Fatal("writer stored sensitive bytes/error")
	}
}

func TestRequestDiagnosticsCompletedWriteRestoresActiveAction(t *testing.T) {
	d := &requestDiagnostics{}
	p := d.begin()
	start := p.stage("action")
	var dst bytes.Buffer
	if n, err := (progressWriter{dst: &dst, progress: p}).Write([]byte("literal")); n != 7 || err != nil {
		t.Fatalf("successful writer changed: %d, %v", n, err)
	}
	s := (&Broker{diagnostics: d}).RequestDiagnostics().Requests[0]
	if s.Stage != "action" || s.Finished || s.WriteCalls != 1 || s.IOStatus != "none" {
		t.Fatalf("completed write falsely owns active action: %+v", s)
	}
	p.owner.mu.Lock()
	retained := p.entry.stageStart
	p.owner.mu.Unlock()
	if !retained.Equal(start) {
		t.Fatal("enclosing action start was reset by nested IO")
	}
	p.finish()
}

func TestRequestDiagnosticsRingEvictionCopyAndConcurrentReads(t *testing.T) {
	d := &requestDiagnostics{}
	b := &Broker{diagnostics: d}
	old := d.begin()
	for i := 0; i < 40; i++ {
		p := d.begin()
		p.stage("decode")
		p.completeStage("decode", time.Now(), io.EOF)
		p.finish()
	}
	old.finish() // an evicted in-flight request cannot replace a newer slot
	s := b.RequestDiagnostics()
	if len(s.Requests) != diagnosticLimit || s.Dropped != 9 || s.Requests[0].Sequence != 10 {
		t.Fatalf("unbounded or incorrect ring: %+v", s)
	}
	s.Requests[0].Stage = "caller-mutated"
	if strings.Contains(b.RequestDiagnostics().Requests[0].Stage, "caller") {
		t.Fatal("snapshot aliases internal state")
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				p := d.begin()
				p.stage("peer")
				_ = b.RequestDiagnostics()
				p.finish()
			}
		}()
	}
	wg.Wait()
	if len(b.RequestDiagnostics().Requests) != diagnosticLimit {
		t.Fatal("concurrent ring exceeded bound")
	}
}
