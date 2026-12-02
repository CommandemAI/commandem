package main

// Mission m-2eef1ff3: the live change-notification stream (web_events.go).
// Each test below names the failure it can show; the controls inside them
// (a gzip wrapper that must break the stream, a stopped digest loop that must
// be noticed) are what keep a green run from being a plumbing check.

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/CommandemAI/commandem/internal/agents"
	eventsv1 "github.com/CommandemAI/commandem/internal/gen/proto/commandem/events/v1"
	"github.com/CommandemAI/commandem/internal/gen/proto/commandem/events/v1/eventsv1connect"
	"github.com/CommandemAI/commandem/internal/nextitem"
)

// eventsFixture is a mutable stand-in for the sources the Bridge reads.
type eventsFixture struct {
	mu         sync.Mutex
	runs       []*agents.AgentRun
	wait       []nextitem.Item
	age        int // changes on every gather: a time-derived field the digest must ignore
	cycleStale bool
}

func (f *eventsFixture) gather(context.Context) bridgeInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.age++
	in := bridgeInput{WaitingSources: okSources(), Stale: f.cycleStale && f.age%4 >= 2}
	for _, it := range f.wait {
		it.Age = time.Duration(f.age * int(time.Second)).String()
		in.Waiting = append(in.Waiting, it)
	}
	in.Runs = append(in.Runs, f.runs...)
	return in
}

func (f *eventsFixture) addRun(id string, phase agents.Phase) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, &agents.AgentRun{RunID: id, Project: "alpha", Phase: phase, Task: "task " + id})
}

func (f *eventsFixture) addWaiting(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.wait = append(f.wait, nextitem.Item{
		ID: id, Kind: "approval", Tier: nextitem.TierDecide, Project: "alpha",
		Reason: "waiting on your approval: " + id, ReasonKind: nextitem.ReasonWaitingOnYou,
	})
}

type eventsRig struct {
	s       *webServer
	fx      *eventsFixture
	baseURL string
	httpSrv *http.Server
}

type eventsRigOpts struct {
	events       bool
	readTimeout  time.Duration
	writeTimeout time.Duration
	wrap         func(http.Handler) http.Handler // sits where gzipAPIResponses sits
}

// newEventsRig serves the web server through the production wrapper
// (gzipAPIResponses) on a real listener, the topology the bare httptest
// recorder tests never exercise.
func newEventsRig(t *testing.T, o eventsRigOpts) *eventsRig {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t, func(c *webConfig) { c.Events = o.events })
	fx := &eventsFixture{}
	s.bridgeGather = fx.gather
	if s.events != nil {
		s.events.tick = 20 * time.Millisecond
		s.events.pingEvery = 100 * time.Millisecond
	}
	wrap := o.wrap
	if wrap == nil {
		wrap = gzipAPIResponses
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := &http.Server{
		Handler:      webRootHandler{Handler: wrap(s), server: s},
		ReadTimeout:  o.readTimeout,
		WriteTimeout: o.writeTimeout,
	}
	go func() { _ = httpSrv.Serve(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
		_ = httpSrv.Close()
	})
	return &eventsRig{s: s, fx: fx, baseURL: "http://" + ln.Addr().String(), httpSrv: httpSrv}
}

func (r *eventsRig) client() eventsv1connect.EventsServiceClient {
	return eventsv1connect.NewEventsServiceClient(&http.Client{}, r.baseURL)
}

// evStream reads one Connect stream on a single goroutine, so a read that
// timed out in next never races the following read.
type evStream struct {
	st *connect.ServerStreamForClient[eventsv1.Event]
	ch chan recvResult
}

type recvResult struct {
	ev  *eventsv1.Event
	err error
}

// watch opens a stream with the given token and headers. The first message
// (or the refusal) is not awaited here.
func (r *eventsRig) watch(ctx context.Context, token string, hdr map[string]string) (*evStream, error) {
	req := connect.NewRequest(&eventsv1.WatchRequest{})
	if token != "" {
		req.Header().Set("Authorization", "Bearer "+token)
	}
	for k, v := range hdr {
		req.Header().Set(k, v)
	}
	st, err := r.client().Watch(ctx, req)
	if err != nil {
		return nil, err
	}
	es := &evStream{st: st, ch: make(chan recvResult, 256)}
	go func() {
		defer close(es.ch)
		for st.Receive() {
			es.ch <- recvResult{ev: st.Msg()}
		}
		err := st.Err()
		if err == nil {
			err = io.EOF
		}
		es.ch <- recvResult{err: err}
	}()
	return es, nil
}

func (es *evStream) Close() { _ = es.st.Close() }

// next reads one event with a deadline.
func next(t *testing.T, es *evStream, d time.Duration) (*eventsv1.Event, error) {
	t.Helper()
	select {
	case res, ok := <-es.ch:
		if !ok {
			return nil, io.EOF
		}
		return res.ev, res.err
	case <-time.After(d):
		return nil, context.DeadlineExceeded
	}
}

func mustHello(t *testing.T, st *evStream) *eventsv1.Hello {
	t.Helper()
	ev, err := next(t, st, 2*time.Second)
	if err != nil {
		t.Fatalf("no hello: %v", err)
	}
	if ev.GetHello() == nil {
		t.Fatalf("first event is not hello: %v", ev)
	}
	return ev.GetHello()
}

func TestEventsRouteAbsentWithoutFlag(t *testing.T) {
	off := newEventsRig(t, eventsRigOpts{})
	for _, token := range []string{"test-web-token", ""} {
		req, _ := http.NewRequest(http.MethodPost, off.baseURL+eventsServicePrefix+"Watch", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("without --events (token %q) status = %d, want 404", token, resp.StatusCode)
		}
	}

	on := newEventsRig(t, eventsRigOpts{events: true})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	st, err := on.watch(ctx, "test-web-token", nil)
	if err != nil {
		t.Fatal(err)
	}
	h := mustHello(t, st)
	if h.GetSchemaVersion() != eventsSchemaVersion || h.GetEpoch() == "" {
		t.Fatalf("hello = %v", h)
	}
	other := newEventsRig(t, eventsRigOpts{events: true})
	if other.s.events.epoch == on.s.events.epoch {
		t.Fatalf("two server starts share epoch %q", on.s.events.epoch)
	}
}

// gzipEverything is the planted bug: the gzip wrapper applied to every
// request regardless of method or path, the way the wrapper would treat the
// stream if it were a GET under /api.
func gzipEverything(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gzw := &gzipResponseWriter{ResponseWriter: w}
		defer gzw.Close()
		next.ServeHTTP(gzw, r)
	})
}

func TestEventsFirstEventArrivesThroughGzipMiddleware(t *testing.T) {
	gz := map[string]string{"Accept-Encoding": "gzip"}
	t.Run("production wrapper", func(t *testing.T) {
		rig := newEventsRig(t, eventsRigOpts{events: true})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		st, err := rig.watch(ctx, "test-web-token", gz)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		mustHello(t, st)
		if d := time.Since(start); d > time.Second {
			t.Fatalf("first event took %v, want < 1s", d)
		}
	})
	t.Run("control: a gzip wrapper on everything breaks it", func(t *testing.T) {
		rig := newEventsRig(t, eventsRigOpts{events: true, wrap: gzipEverything})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		st, err := rig.watch(ctx, "test-web-token", gz)
		if err != nil {
			t.Fatalf("watch: %v", err)
		}
		ev, err := next(t, st, time.Second)
		if err == nil {
			t.Fatalf("the planted gzip wrapper still delivered %v within 1s: this test cannot fail", ev)
		}
		t.Logf("control: the gzip-wrapped stream failed as planted: %v", err)
	})
}

func TestEventsStreamOutlivesServerTimeouts(t *testing.T) {
	rig := newEventsRig(t, eventsRigOpts{events: true, readTimeout: 250 * time.Millisecond, writeTimeout: 250 * time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := rig.watch(ctx, "test-web-token", nil)
	if err != nil {
		t.Fatal(err)
	}
	mustHello(t, st)
	deadline := time.Now().Add(900 * time.Millisecond) // > 3x the timeouts
	pings := 0
	for time.Now().Before(deadline) {
		ev, err := next(t, st, time.Second)
		if err != nil {
			t.Fatalf("stream died after %d pings, before outliving the 250ms server timeouts: %v", pings, err)
		}
		if ev.GetPing() != nil {
			pings++
		}
	}
	if pings < 3 {
		t.Fatalf("only %d pings in 900ms", pings)
	}
}

// watchLiveness is the client-side rule: a stream whose pings stop for two
// intervals is down even though the socket is still open. down is closed when
// that happens.
func watchLiveness(es *evStream, pingEvery time.Duration) (down, ended <-chan struct{}) {
	d, end := make(chan struct{}), make(chan struct{})
	seen := make(chan struct{}, 1024)
	go func() {
		defer close(end)
		for res := range es.ch {
			if res.ev.GetPing() != nil {
				seen <- struct{}{}
			}
		}
	}()
	go func() {
		missed := 0
		tk := time.NewTicker(pingEvery + pingEvery/2)
		defer tk.Stop()
		for range tk.C {
			got := false
			for len(seen) > 0 {
				<-seen
				got = true
			}
			if got {
				missed = 0
				continue
			}
			if missed++; missed >= 2 {
				close(d)
				return
			}
		}
	}()
	return d, end
}

func TestEventsStoppedDigestLoopIsDetectedByMissedPings(t *testing.T) {
	rig := newEventsRig(t, eventsRigOpts{events: true})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st, err := rig.watch(ctx, "test-web-token", nil)
	if err != nil {
		t.Fatal(err)
	}
	mustHello(t, st)
	down, ended := watchLiveness(st, rig.s.events.pingEvery)

	select {
	case <-down:
		t.Fatal("a healthy stream was declared down")
	case <-time.After(10 * rig.s.events.pingEvery):
	}

	rig.s.events.stopDigest.Store(true) // the socket stays open
	select {
	case <-down:
	case <-time.After(15 * rig.s.events.pingEvery):
		t.Fatal("two missed pings were not detected after the digest loop stopped")
	}
	// The break was in the origin, not the transport: the connection is still
	// open (the client's reader has not seen the stream end or error).
	select {
	case <-ended:
		t.Fatal("the stream ended: this does not discriminate a stalled origin from a closed socket")
	default:
	}
}

func fetchBridgeDigest(t *testing.T, rig *eventsRig) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, rig.baseURL+"/api/bridge", nil)
	req.Header.Set("Authorization", "Bearer test-web-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var br bridgeResponse
	if err := json.NewDecoder(resp.Body).Decode(&br); err != nil {
		t.Fatal(err)
	}
	return bridgeDigest(br)
}

func TestEventsChangedIsNeverAheadOfTheEndpoint(t *testing.T) {
	rig := newEventsRig(t, eventsRigOpts{events: true})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	st, err := rig.watch(ctx, "test-web-token", nil)
	if err != nil {
		t.Fatal(err)
	}
	mustHello(t, st)

	awaitChanged := func(topic eventsv1.Topic) *eventsv1.Changed {
		t.Helper()
		for {
			ev, err := next(t, st, 2*time.Second)
			if err != nil {
				t.Fatalf("no changed %v within 2s of the mutation: %v", topic, err)
			}
			if c := ev.GetChanged(); c != nil && c.GetTopic() == topic {
				return c
			}
		}
	}

	rig.fx.addRun("seed", agents.Executing)
	awaitChanged(eventsv1.Topic_TOPIC_BRIDGE)
	// Let the seed's other topic events (lanes) arrive and settle: wait for a
	// 300ms window with no changed event (pings do not count).
	for settled := false; !settled; {
		settled = true
		end := time.Now().Add(300 * time.Millisecond)
		for time.Now().Before(end) {
			ev, err := next(t, st, 50*time.Millisecond)
			if err == nil && ev.GetChanged() != nil {
				settled = false
			}
		}
	}
	// Quiet: the fixture's age field moves on every gather, so a digest that
	// kept time-derived fields would emit changed here.
	end := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(end) {
		ev, err := next(t, st, 50*time.Millisecond)
		if err == nil && ev.GetChanged() != nil {
			t.Fatalf("changed %v with no change in the sources (a time-derived field leaked into the digest)", ev.GetChanged())
		}
	}

	var lastSeq uint64
	steps := []func(){
		func() { rig.fx.addRun("r2", agents.Queued) },
		func() { rig.fx.addWaiting("a1") },
		func() { rig.fx.addRun("r3", agents.Planning) },
	}
	for i, mutate := range steps {
		mutate()
		c := awaitChanged(eventsv1.Topic_TOPIC_BRIDGE)
		if c.GetSeq() <= lastSeq {
			t.Fatalf("step %d: seq %d did not increase past %d", i, c.GetSeq(), lastSeq)
		}
		lastSeq = c.GetSeq()
		got, want := fetchBridgeDigest(t, rig), rig.s.events.lastDigest(eventsv1.Topic_TOPIC_BRIDGE)
		if got != want {
			t.Fatalf("step %d: /api/bridge digest %s != emitted digest %s: the stream ran ahead of the endpoint", i, got, want)
		}
	}
}

func TestEventsLimits(t *testing.T) {
	rig := newEventsRig(t, eventsRigOpts{events: true})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	open := func() (*evStream, error) {
		sctx, scancel := context.WithCancel(ctx)
		st, err := rig.watch(sctx, "test-web-token", nil)
		if err != nil {
			scancel()
			return nil, err
		}
		ev, err := next(t, st, 2*time.Second)
		if err != nil {
			scancel()
			return nil, err
		}
		_ = ev
		t.Cleanup(scancel)
		return st, nil
	}
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open(); err != nil {
		t.Fatal(err)
	}
	_, err = open()
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("third stream for one token: err = %v, want resource_exhausted", err)
	}
	// Closing one frees the slot.
	a.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err = open(); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("slot never freed after closing a stream: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// The total cap, with the per-token cap out of the way.
	total := newEventsRig(t, eventsRigOpts{events: true})
	total.s.events.perToken, total.s.events.total = 10, 3
	for i := 0; i < 3; i++ {
		sctx, scancel := context.WithCancel(ctx)
		t.Cleanup(scancel)
		st, err := total.watch(sctx, "test-web-token", nil)
		if err != nil {
			t.Fatal(err)
		}
		mustHello(t, st)
	}
	st, err := total.watch(ctx, "test-web-token", nil)
	if err == nil {
		_, err = next(t, st, 2*time.Second)
	}
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("fourth stream over the total cap: err = %v, want resource_exhausted", err)
	}
}

func TestEventsAuth(t *testing.T) {
	rig := newEventsRig(t, eventsRigOpts{events: true})
	readToken, _ := webRoutesDispatchScopeFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for name, token := range map[string]string{"no token": "", "wrong token": "not-the-token"} {
		st, err := rig.watch(ctx, token, nil)
		if err == nil {
			_, err = next(t, st, 2*time.Second)
		}
		if err == nil || connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Fatalf("%s: err = %v, want unauthenticated", name, err)
		}
	}

	// A read-scoped paired device is enough: the stream is a read.
	st, err := rig.watch(ctx, readToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	mustHello(t, st)
}

func TestEventsTopicsMatchVocab(t *testing.T) {
	v := loadVocab(t)
	var got []string
	for _, topic := range eventsTopics {
		got = append(got, strings.ToLower(strings.TrimPrefix(topic.String(), "TOPIC_")))
	}
	assertSetEqual(t, "event_topics", got, v.EventTopics)
	if len(eventsv1.Topic_name) != len(eventsTopics)+1 { // + TOPIC_UNSPECIFIED
		t.Fatalf("proto has %d topics, the server delivers %d", len(eventsv1.Topic_name)-1, len(eventsTopics))
	}
}

func TestEventsBridgeIgnoresIdleCacheRefreshes(t *testing.T) {
	rig := newEventsRig(t, eventsRigOpts{events: true})
	rig.fx.mu.Lock()
	rig.fx.cycleStale = true
	rig.fx.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stream, err := rig.watch(ctx, "test-web-token", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	mustHello(t, stream)

	countBridgeChanges := func() int {
		t.Helper()
		changes := 0
		rig.fx.mu.Lock()
		start := rig.fx.age
		rig.fx.mu.Unlock()
		// End on a ping after two complete stale/fresh cycles. Counting
		// gathers keeps a delayed ticker from shortening the window.
		for {
			event, err := next(t, stream, 2*time.Second)
			if err != nil {
				t.Fatalf("watch ended before the observation window: %v", err)
			}
			if event.GetPing() != nil {
				rig.fx.mu.Lock()
				elapsed := rig.fx.age - start
				rig.fx.mu.Unlock()
				if elapsed >= 8 {
					return changes
				}
			}
			if change := event.GetChanged(); change != nil && change.GetTopic() == eventsv1.Topic_TOPIC_BRIDGE {
				changes++
			}
		}
	}
	if got := countBridgeChanges(); got != 0 {
		t.Errorf("idle cache refreshes emitted %d Bridge changes, want 0", got)
	}
	rig.fx.addRun("real-change", agents.Executing)
	if got := countBridgeChanges(); got != 1 {
		t.Errorf("one content mutation emitted %d Bridge changes, want 1", got)
	}
}
