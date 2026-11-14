package chattransport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"strings"
	"sync"
	"time"
)

type lease struct {
	id         uint64
	owner      Owner
	generation uint64
	barrier    uint64
	delivered  uint64
	synced     bool
}

type session struct {
	mu           sync.Mutex
	ctx          context.Context
	lifetime     context.Context
	cancel       context.CancelFunc
	limits       Limits
	epoch        string
	fn           func(context.Context, io.Reader, io.Writer) error
	lookup       func(context.Context, int) ProcessStatus
	lookupSlots  chan struct{}
	expire       func()
	input        *io.PipeReader
	inputWriter  *io.PipeWriter
	commands     chan []byte
	done         chan struct{}
	callbackDone chan struct{}
	notify       chan struct{}
	started      bool
	terminal     bool
	replayOnly   bool
	err          error
	owner        Owner
	generation   uint64
	current      *lease
	detachSerial uint64
	events       []Event
	eventBytes   int
	high         uint64
	acked        uint64
	commandHigh  uint64
	history      []Receipt
}

func newSession(ctx context.Context, cfg Config, epoch string) *session {
	lifetime := ctx
	ctx, cancel := context.WithCancel(ctx)
	reader, writer := io.Pipe()
	s := &session{ctx: ctx, lifetime: lifetime, cancel: cancel, limits: cfg.Limits, epoch: epoch, fn: cfg.Session,
		lookup: cfg.LookupProcess, lookupSlots: make(chan struct{}, cfg.Limits.MaxClients+1),
		input: reader, inputWriter: writer, commands: make(chan []byte, cfg.Limits.PendingCommands),
		done: make(chan struct{}), callbackDone: make(chan struct{}), notify: make(chan struct{})}
	go s.forwardCommands()
	return s
}

// A callback which ignores context is not proof of death. Slot capacity bounds
// outstanding trusted lookup callbacks; timeout returns uncertainty even if a
// broken injected callback has not returned yet. Defaults honor the context.
func (s *session) boundedLookup(parent context.Context, pid int) ProcessStatus {
	ctx, cancel := context.WithTimeout(parent, s.limits.LookupTimeout)
	defer cancel()
	select {
	case s.lookupSlots <- struct{}{}:
	case <-ctx.Done():
		return ProcessStatus{State: ProcessUnknown}
	}
	result := make(chan ProcessStatus, 1)
	go func() { defer func() { <-s.lookupSlots }(); result <- s.lookup(ctx, pid) }()
	select {
	case value := <-result:
		if ctx.Err() != nil || (value.State != ProcessAlive && value.State != ProcessDead) || (value.State == ProcessAlive && strings.TrimSpace(value.Birth) == "") {
			return ProcessStatus{State: ProcessUnknown}
		}
		return value
	case <-ctx.Done():
		return ProcessStatus{State: ProcessUnknown}
	}
}

func (s *session) floorLocked() uint64 {
	if len(s.events) > 0 {
		return s.events[0].Sequence
	}
	return s.high + 1
}
func (s *session) commandFloorLocked() uint64 {
	if len(s.history) > 0 {
		return s.history[0].Ordinal
	}
	return s.commandHigh + 1
}
func (s *session) changedLocked() { close(s.notify); s.notify = make(chan struct{}) }

func (s *session) status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{Generation: s.generation, Owner: s.owner, Detached: s.current == nil,
		Synced: s.current != nil && s.current.synced, HighWater: s.high, Floor: s.floorLocked(),
		CommandHighWater: s.commandHigh, CommandFloor: s.commandFloorLocked(), Terminal: s.terminal}
}

func (s *session) attach(ctx context.Context, owner Owner, id, expected, offset uint64) (*lease, AttachInfo, error) {
	s.mu.Lock()
	if s.terminal && !s.replayOnly {
		s.mu.Unlock()
		return nil, AttachInfo{}, problem(ErrStopped)
	}
	if expected != s.generation {
		s.mu.Unlock()
		return nil, AttachInfo{}, problem(ErrGeneration)
	}
	if offset < s.floorLocked()-1 || offset > s.high {
		s.mu.Unlock()
		return nil, AttachInfo{}, problem(ErrGap)
	}
	previous, generation, current := s.owner, s.generation, s.current
	if generation > 0 && previous != owner && current != nil {
		s.mu.Unlock()
		return nil, AttachInfo{}, problem(ErrOwnerLive)
	}
	s.mu.Unlock()
	if generation > 0 && previous != owner {
		observed := s.boundedLookup(ctx, previous.PID)
		if observed.State == ProcessUnknown {
			return nil, AttachInfo{}, problem(ErrOwnerUnknown)
		}
		if observed.State == ProcessAlive && observed.Birth == previous.Birth {
			return nil, AttachInfo{}, problem(ErrOwnerLive)
		}
	}
	s.mu.Lock()
	if (s.terminal && !s.replayOnly) || (s.ctx.Err() != nil && !s.terminal) {
		s.mu.Unlock()
		return nil, AttachInfo{}, problem(ErrStopped)
	}
	// The death observation above is not authoritative after another owner or
	// link wins. Never hold the lease lock across the potentially slow lookup.
	if s.generation != generation || s.owner != previous || s.current != current {
		s.mu.Unlock()
		return nil, AttachInfo{}, problem(ErrGeneration)
	}
	if offset < s.floorLocked()-1 || offset > s.high {
		s.mu.Unlock()
		return nil, AttachInfo{}, problem(ErrGap)
	}
	if s.generation == math.MaxUint64 {
		s.mu.Unlock()
		return nil, AttachInfo{}, problem(ErrStopped)
	}
	s.generation++
	s.owner = owner
	s.detachSerial++
	link := &lease{id: id, owner: owner, generation: s.generation, barrier: s.high, delivered: offset}
	s.current = link
	info := AttachInfo{Epoch: s.epoch, Generation: s.generation, Barrier: link.barrier,
		Floor: s.floorLocked(), HighWater: s.high, CommandHighWater: s.commandHigh,
		CommandFloor: s.commandFloorLocked(), Owner: owner, Limits: s.limits, Terminal: s.terminal}
	start := !s.started && !s.terminal
	if start {
		s.started = true
	}
	s.changedLocked()
	s.mu.Unlock()
	if start {
		go func() {
			defer close(s.callbackDone)
			defer s.input.Close()
			if s.ctx.Err() != nil {
				return
			}
			writer := &eventWriter{session: s}
			err := s.fn(s.leaseContext(s.ctx), s.input, writer)
			if err == nil {
				err = writer.finalize()
			}
			s.finish(err)
		}()
	}
	return link, info, nil
}

func (s *session) detach(link *lease) {
	s.mu.Lock()
	if s.current != link {
		s.mu.Unlock()
		return
	}
	s.current = nil
	s.detachSerial++
	serial := s.detachSerial
	s.changedLocked()
	s.mu.Unlock()
	go func() {
		timer := time.NewTimer(s.limits.DetachedTTL)
		defer timer.Stop()
		select {
		case <-s.lifetime.Done():
			return
		case <-timer.C:
		}
		s.mu.Lock()
		if s.current != nil || s.detachSerial != serial {
			s.mu.Unlock()
			return
		}
		// Expiry is a session-owned terminal decision, not a caller's liveness
		// inference. Attachment and expiry are serialized at this transition.
		s.finishLocked(problem(ErrStopped))
		s.replayOnly = false
		s.mu.Unlock()
		if s.expire != nil {
			s.expire()
		}
	}()
}

func (s *session) checkLocked(link *lease, generation uint64, synced bool) error {
	if s.current != link || link.generation != generation {
		return problem(ErrGeneration)
	}
	if synced && !link.synced {
		return problem(ErrNotSynced)
	}
	return nil
}

func (s *session) synchronize(link *lease, generation, barrier uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkLocked(link, generation, false); err != nil {
		return err
	}
	if barrier != link.barrier || link.delivered < barrier {
		return problem(ErrNotSynced)
	}
	link.synced = true
	return nil
}

func (s *session) stop(link *lease, generation uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkLocked(link, generation, false); err != nil {
		return err
	}
	// Authority is committed before any reply I/O. A slow reply cannot let a
	// new lease win and then be terminated by this older owner's Stop.
	s.finishLocked(problem(ErrStopped))
	s.replayOnly = false
	return nil
}

func (s *session) pull(link *lease, generation, after uint64, limit int) ([]Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkLocked(link, generation, false); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > s.limits.JournalEvents {
		return nil, problem(ErrCapacity)
	}
	if after < s.floorLocked()-1 || after > s.high || after > link.delivered {
		return nil, problem(ErrGap)
	}
	var events []Event
	for _, event := range s.events {
		if event.Sequence > after {
			events = append(events, Event{Sequence: event.Sequence, Payload: append(json.RawMessage(nil), event.Payload...)})
			if len(events) == limit {
				break
			}
		}
	}
	if len(events) > 0 && events[len(events)-1].Sequence > link.delivered {
		link.delivered = events[len(events)-1].Sequence
	}
	if len(events) == 0 && s.terminal && s.err != nil {
		return nil, problem(ErrStopped)
	}
	return events, nil
}

func (s *session) ack(link *lease, generation, offset uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkLocked(link, generation, true); err != nil {
		return err
	}
	if offset > link.delivered || offset > s.high || offset < s.acked {
		return problem(ErrGap)
	}
	s.acked = offset
	i := 0
	for i < len(s.events) && s.events[i].Sequence <= offset {
		s.eventBytes -= len(s.events[i].Payload)
		s.events[i].Payload = nil
		i++
	}
	s.events = s.events[i:]
	s.changedLocked()
	return nil
}

func (s *session) submit(link *lease, generation, ordinal uint64, payload json.RawMessage) (Receipt, error) {
	if !validPayload(payload, s.limits.CommandBytes) {
		return Receipt{}, problem(ErrFrame)
	}
	var line bytes.Buffer
	if err := json.Compact(&line, payload); err != nil {
		return Receipt{}, problem(ErrFrame)
	}
	digest := sha256.Sum256(payload)
	encoded := hex.EncodeToString(digest[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkLocked(link, generation, true); err != nil {
		return Receipt{}, err
	}
	if ordinal == 0 {
		return Receipt{}, problem(ErrOrdinal)
	}
	if ordinal <= s.commandHigh {
		for _, receipt := range s.history {
			if receipt.Ordinal == ordinal {
				if receipt.Digest != encoded {
					return Receipt{}, problem(ErrConflict)
				}
				receipt.Duplicate = true
				return receipt, nil
			}
		}
		return Receipt{}, problem(ErrCommandGap)
	}
	if s.terminal {
		return Receipt{}, problem(ErrStopped)
	}
	if s.commandHigh == math.MaxUint64 || ordinal != s.commandHigh+1 {
		return Receipt{}, problem(ErrOrdinal)
	}
	if len(s.commands) == cap(s.commands) {
		return Receipt{}, problem(ErrCapacity)
	}
	receipt := Receipt{Ordinal: ordinal, Digest: encoded}
	s.commandHigh = ordinal
	s.history = append(s.history, receipt)
	if len(s.history) > s.limits.CommandHistory {
		s.history = s.history[1:]
	}
	// Admission is recorded before forwarding. This queue belongs to session
	// lifetime, not the socket/request context: detach cannot drop an admission.
	// Stable input is NDJSON even for a trusted direct caller supplying pretty
	// JSON. The digest still identifies the exact original admission bytes.
	s.commands <- append(append([]byte(nil), line.Bytes()...), '\n')
	return receipt, nil
}

func (s *session) forwardCommands() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case data := <-s.commands:
			if _, err := s.inputWriter.Write(data); err != nil {
				return
			}
		}
	}
}

func (s *session) appendEvent(payload []byte) error {
	for {
		s.mu.Lock()
		if s.terminal {
			s.mu.Unlock()
			return problem(ErrStopped)
		}
		if len(s.events) < s.limits.JournalEvents && s.eventBytes+len(payload) <= s.limits.JournalBytes {
			if s.high == math.MaxUint64 {
				s.mu.Unlock()
				s.finish(problem(ErrStopped))
				return problem(ErrStopped)
			}
			s.high++
			s.events = append(s.events, Event{Sequence: s.high, Payload: append(json.RawMessage(nil), payload...)})
			s.eventBytes += len(payload)
			s.changedLocked()
			s.mu.Unlock()
			return nil
		}
		changed := s.notify
		s.mu.Unlock()
		select {
		case <-s.ctx.Done():
			return problem(ErrStopped)
		case <-changed:
		}
	}
}

func (s *session) finishLocked(err error) {
	if s.terminal {
		return
	}
	// A successful callback may leave its final journal available for read-only
	// drain. Explicit Stop/expiry/errors never authorize a new attachment.
	s.terminal = true
	s.replayOnly = err == nil
	s.err = err
	s.cancel()
	s.inputWriter.Close()
	close(s.done)
	if !s.started {
		close(s.callbackDone)
	}
	s.changedLocked()
}
func (s *session) finish(err error) { s.mu.Lock(); defer s.mu.Unlock(); s.finishLocked(err) }
func (s *session) error() error     { s.mu.Lock(); defer s.mu.Unlock(); return s.err }

type eventWriter struct {
	mu      sync.Mutex
	session *session
	pending []byte
}

func (w *eventWriter) finalize() error {
	// A callback returning while a writer is still active is not a clean stream
	// completion. Avoid waiting on a backpressured writer during cancellation.
	if !w.mu.TryLock() {
		return problem(ErrFrame)
	}
	defer w.mu.Unlock()
	if len(w.pending) != 0 {
		return problem(ErrFrame)
	}
	return nil
}

func (w *eventWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	written := 0
	for len(data) > 0 {
		at := bytes.IndexByte(data, '\n')
		part := data
		if at >= 0 {
			part = data[:at]
		}
		if len(w.pending)+len(part) > w.session.limits.EventBytes {
			w.session.finish(problem(ErrCapacity))
			return written, problem(ErrCapacity)
		}
		w.pending = append(w.pending, part...)
		written += len(part)
		data = data[len(part):]
		if at < 0 {
			break
		}
		if !validPayload(w.pending, w.session.limits.EventBytes) {
			w.session.finish(problem(ErrFrame))
			return written, problem(ErrFrame)
		}
		if err := w.session.appendEvent(w.pending); err != nil {
			return written, err
		}
		w.pending = nil
		written++
		data = data[1:]
	}
	return written, nil
}
