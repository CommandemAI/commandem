package main

// Live change notifications (Mission m-2eef1ff3), shipped dark behind
// `commandem web --events`. A ConnectRPC server stream says THAT a topic
// changed (bridge, needs_you, lanes), never what changed; a client refetches
// the matching REST endpoint. Nothing is persisted and nothing is replayed:
// seq is in memory and epoch changes on every server start.
//
// Origin: one digest goroutine, alive only while a stream is open, builds the
// same bridge input /api/bridge builds about every 2 seconds, hashes a
// time-free projection of it and emits `changed` when a hash moves. Pings are
// sent by that same goroutine, so a stuck origin shows up as missed pings
// instead of a healthy-looking socket.
//
// Transport pitfalls this file answers (found in the design consult):
//   - gzipAPIResponses only wraps GET /api/*; the Connect path is POST and not
//     under /api, so no buffering writer sits between Send and the wire.
//   - net/http's WriteTimeout is an absolute deadline from the request start,
//     so Watch sets a fresh deadline before every write instead (this also
//     bounds a stalled peer to eventsWriteStall).

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"

	eventsv1 "github.com/CommandemAI/commandem/internal/gen/proto/commandem/events/v1"
	"github.com/CommandemAI/commandem/internal/gen/proto/commandem/events/v1/eventsv1connect"
)

const (
	eventsSchemaVersion = 1
	// eventsServicePrefix is the Connect path of EventsService.
	eventsServicePrefix = "/commandem.events.v1.EventsService/"

	eventsTick        = 2 * time.Second
	eventsPingEvery   = 20 * time.Second
	eventsWriteStall  = 10 * time.Second
	eventsGatherLimit = 20 * time.Second
	eventsPerToken    = 2
	eventsTotal       = 16
)

// eventsTopics is the topic set, in the order events are delivered.
var eventsTopics = []eventsv1.Topic{
	eventsv1.Topic_TOPIC_BRIDGE,
	eventsv1.Topic_TOPIC_NEEDS_YOU,
	eventsv1.Topic_TOPIC_LANES,
}

// eventsProjection is one digest per topic.
type eventsProjection map[eventsv1.Topic]string

type eventsSub struct {
	tokenKey string
	notify   chan struct{} // capacity 1: a wake-up, never a queue

	mu      sync.Mutex
	pending map[eventsv1.Topic]uint64 // newest seq per topic: coalesced, bounded by the topic count
	ping    bool
}

func (sb *eventsSub) wake() {
	select {
	case sb.notify <- struct{}{}:
	default:
	}
}

type eventsHub struct {
	srv   *webServer
	epoch string

	// Timings are fields so tests can shorten them; production uses the consts.
	tick, pingEvery, writeStall time.Duration
	perToken, total             int

	// gather builds the input the digest reads. It is the same builder the
	// /api/bridge handler uses.
	gather func(context.Context) bridgeInput

	// stopDigest is the planted-break seam: while set the digest loop does
	// nothing (no digest, no ping) and the sockets stay open.
	stopDigest atomic.Bool

	mu      sync.Mutex
	seq     uint64
	subs    map[*eventsSub]struct{}
	perTok  map[string]int
	digests eventsProjection
	cancel  context.CancelFunc
	done    chan struct{}
}

func newEventsHub(s *webServer) *eventsHub {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return &eventsHub{
		srv:        s,
		epoch:      hex.EncodeToString(b[:]),
		tick:       eventsTick,
		pingEvery:  eventsPingEvery,
		writeStall: eventsWriteStall,
		perToken:   eventsPerToken,
		total:      eventsTotal,
		gather:     s.bridgeInputFor,
		subs:       map[*eventsSub]struct{}{},
		perTok:     map[string]int{},
	}
}

// lastDigest is the digest most recently emitted (or baselined) for a topic.
func (h *eventsHub) lastDigest(t eventsv1.Topic) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.digests[t]
}

// subscribe registers a stream, or refuses it when a limit is hit. The first
// subscriber starts the digest loop and waits for its baseline so nothing
// that changed before the hello is missed.
func (h *eventsHub) subscribe(tokenKey string) (*eventsSub, error) {
	h.mu.Lock()
	if len(h.subs) >= h.total {
		h.mu.Unlock()
		return nil, connect.NewError(connect.CodeResourceExhausted, errEventsLimit("too many open event streams"))
	}
	if h.perTok[tokenKey] >= h.perToken {
		h.mu.Unlock()
		return nil, connect.NewError(connect.CodeResourceExhausted, errEventsLimit("this token already has the maximum open event streams"))
	}
	sb := &eventsSub{tokenKey: tokenKey, notify: make(chan struct{}, 1), pending: map[eventsv1.Topic]uint64{}}
	h.subs[sb] = struct{}{}
	h.perTok[tokenKey]++
	start := h.cancel == nil
	var loopCtx context.Context
	if start {
		var cancel context.CancelFunc
		loopCtx, cancel = context.WithCancel(context.Background())
		h.cancel = cancel
		h.done = make(chan struct{})
		h.digests = nil
	}
	h.mu.Unlock()

	if start {
		base := h.project(loopCtx)
		h.mu.Lock()
		h.digests = base
		done := h.done
		h.mu.Unlock()
		go h.loop(loopCtx, done)
	}
	return sb, nil
}

type errEventsLimit string

func (e errEventsLimit) Error() string { return string(e) }

func (h *eventsHub) unsubscribe(sb *eventsSub) {
	h.mu.Lock()
	delete(h.subs, sb)
	if h.perTok[sb.tokenKey]--; h.perTok[sb.tokenKey] <= 0 {
		delete(h.perTok, sb.tokenKey)
	}
	var cancel context.CancelFunc
	var done chan struct{}
	if len(h.subs) == 0 && h.cancel != nil {
		cancel, done = h.cancel, h.done
		h.cancel, h.done = nil, nil
		// Cancel under the lock so the old loop, which checks its context
		// under the same lock before touching digests, cannot race a new
		// loop started by the next subscriber.
		cancel()
	}
	h.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (h *eventsHub) project(ctx context.Context) eventsProjection {
	gctx, cancel := context.WithTimeout(ctx, eventsGatherLimit)
	defer cancel()
	return projectEvents(h.gather(gctx), time.Now())
}

func (h *eventsHub) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	t := time.NewTicker(h.tick)
	defer t.Stop()
	lastPing := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if h.stopDigest.Load() {
			continue
		}
		next := h.project(ctx)
		if ctx.Err() != nil {
			return
		}
		h.mu.Lock()
		if ctx.Err() != nil {
			h.mu.Unlock()
			return
		}
		for _, topic := range eventsTopics {
			if next[topic] == h.digests[topic] {
				continue
			}
			h.digests[topic] = next[topic]
			h.seq++
			for sb := range h.subs {
				sb.mu.Lock()
				sb.pending[topic] = h.seq
				sb.mu.Unlock()
				sb.wake()
			}
		}
		if time.Since(lastPing) >= h.pingEvery {
			lastPing = time.Now()
			for sb := range h.subs {
				sb.mu.Lock()
				sb.ping = true
				sb.mu.Unlock()
				sb.wake()
			}
		}
		h.mu.Unlock()
	}
}

// bridgeInputFor is the one place the Bridge input is gathered, so the digest
// and /api/bridge cannot read different sources.
func (s *webServer) bridgeInputFor(ctx context.Context) bridgeInput {
	if s.bridgeGather != nil {
		return s.bridgeGather(ctx)
	}
	return s.gatherBridge(ctx)
}

// projectEvents derives every topic digest from one bridge input.
func projectEvents(in bridgeInput, now time.Time) eventsProjection {
	var needs, lanes []string
	for _, it := range in.Waiting {
		if !bridgeIsWaitingOnYou(it) {
			continue
		}
		needs = append(needs, strings.Join([]string{it.ID, it.Kind, it.Tier, it.Project, it.Reason, it.Detail, it.Ref, it.Node}, "\x1f"))
	}
	for _, run := range in.Runs {
		lanes = append(lanes, strings.Join([]string{run.RunID, run.Project, string(run.Phase), run.Node}, "\x1f"))
	}
	sort.Strings(needs)
	sort.Strings(lanes)
	return eventsProjection{
		eventsv1.Topic_TOPIC_BRIDGE:    bridgeDigest(buildBridge(in, now)),
		eventsv1.Topic_TOPIC_NEEDS_YOU: eventsHash(needs),
		eventsv1.Topic_TOPIC_LANES:     eventsHash(lanes),
	}
}

func eventsHash(parts []string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

// bridgeDigest hashes Bridge content that warrants a refetch. The snapshot
// cache can go stale and refresh without changing that content. Keep its
// freshness flag on the REST response and out of the stream digest, just
// like timestamps and row ages.
func bridgeDigest(resp bridgeResponse) string {
	resp.GeneratedAt = ""
	resp.Stale = false
	cards := make([]bridgeCardJSON, len(resp.Cards))
	for i, c := range resp.Cards {
		rows := make([]bridgeRowJSON, len(c.Rows))
		copy(rows, c.Rows)
		for j := range rows {
			rows[j].Age = ""
		}
		c.Rows = rows
		cards[i] = c
	}
	resp.Cards = cards
	b, _ := json.Marshal(resp)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// eventsConn is what the request middleware hands the Watch handler.
type eventsConn struct {
	rc       *http.ResponseController
	tokenKey string
	// stillAuthorized re-checks the token; called at each ping so a revoked
	// device's open stream ends.
	stillAuthorized func() bool
}

type eventsConnKey struct{}

type eventsService struct{ hub *eventsHub }

var _ eventsv1connect.EventsServiceHandler = eventsService{}

func (e eventsService) Watch(ctx context.Context, _ *connect.Request[eventsv1.WatchRequest], stream *connect.ServerStream[eventsv1.Event]) error {
	conn, _ := ctx.Value(eventsConnKey{}).(*eventsConn)
	if conn == nil {
		return connect.NewError(connect.CodeInternal, errEventsLimit("events connection context missing"))
	}
	h := e.hub
	sb, err := h.subscribe(conn.tokenKey)
	if err != nil {
		return err
	}
	defer h.unsubscribe(sb)

	send := func(ev *eventsv1.Event) error {
		// One bounded write: the server-wide WriteTimeout was cleared, so a
		// stalled peer is dropped here after writeStall instead.
		_ = conn.rc.SetWriteDeadline(time.Now().Add(h.writeStall))
		return stream.Send(ev)
	}
	if err := send(&eventsv1.Event{Event: &eventsv1.Event_Hello{Hello: &eventsv1.Hello{
		SchemaVersion: eventsSchemaVersion, Epoch: h.epoch,
	}}}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-sb.notify:
		}
		sb.mu.Lock()
		pending, ping := sb.pending, sb.ping
		sb.pending, sb.ping = map[eventsv1.Topic]uint64{}, false
		sb.mu.Unlock()
		for _, topic := range eventsTopics {
			seq, ok := pending[topic]
			if !ok {
				continue
			}
			if err := send(&eventsv1.Event{Event: &eventsv1.Event_Changed{Changed: &eventsv1.Changed{Topic: topic, Seq: seq}}}); err != nil {
				return err
			}
		}
		if ping {
			if conn.stillAuthorized != nil && !conn.stillAuthorized() {
				return connect.NewError(connect.CodeUnauthenticated, errEventsLimit("token no longer valid"))
			}
			if err := send(&eventsv1.Event{Event: &eventsv1.Event_Ping{Ping: &eventsv1.Ping{}}}); err != nil {
				return err
			}
		}
	}
}

// serveEvents runs after the web auth gate. It hands the request to the
// Connect handler with the connection's ResponseController, which Watch uses
// to replace the server's absolute WriteTimeout with a per-write deadline.
// (ReadTimeout needs no handling: a stream outlives it, see
// TestEventsStreamOutlivesServerTimeouts.)
func (s *webServer) serveEvents(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	token := bearerToken(r)
	sum := sha256.Sum256([]byte(token))
	conn := &eventsConn{
		rc:       rc,
		tokenKey: hex.EncodeToString(sum[:8]),
		stillAuthorized: func() bool {
			return bearerAuth(r, s.cfg.Token) || s.devices.authenticate(token)
		},
	}
	s.eventsHandler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), eventsConnKey{}, conn)))
}

// enableEvents mounts the stream; called only when --events is set.
func (s *webServer) enableEvents() {
	s.events = newEventsHub(s)
	_, s.eventsHandler = eventsv1connect.NewEventsServiceHandler(eventsService{hub: s.events})
}
