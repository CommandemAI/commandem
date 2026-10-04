package capbroker

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

const diagnosticLimit = 32

// RequestProgress is deliberately content-free: no request, caller identity,
// raw error, token, nonce, path or authorization result enters this contract.
// Durations are monotonic microseconds, not a controlled performance benchmark.
type RequestProgress struct {
	Sequence       uint64 `json:"sequence"`
	Stage          string `json:"stage"`
	ElapsedMicros  int64  `json:"elapsed_us"`
	StageMicros    int64  `json:"stage_us"`
	ScheduleMicros int64  `json:"schedule_us"`
	PeerMicros     int64  `json:"peer_us"`
	SnapshotMicros int64  `json:"snapshot_us"`
	DecodeMicros   int64  `json:"decode_us"`
	ActionMicros   int64  `json:"action_us"`
	WriteMicros    int64  `json:"write_us"`
	WriteCalls     uint64 `json:"write_calls"`
	IOStatus       string `json:"io_status"`
	Finished       bool   `json:"finished"`
}

// RequestDiagnostics returns only the most recently admitted 32 requests.
// Active records can be evicted too: Dropped makes that loss explicit. It is
// ephemeral process memory; this API does not write files or send telemetry.
type RequestDiagnostics struct {
	Schema   int               `json:"schema"`
	Enabled  bool              `json:"enabled"`
	Dropped  uint64            `json:"dropped"`
	Requests []RequestProgress `json:"requests"`
}

type progressEntry struct {
	RequestProgress
	start      time.Time
	stageStart time.Time
}

type requestDiagnostics struct {
	mu      sync.Mutex
	entries []*progressEntry
	next    uint64
	dropped uint64
}

func (d *requestDiagnostics) begin() *requestProgress {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.next++
	start := time.Now()
	e := &progressEntry{RequestProgress: RequestProgress{Sequence: d.next, Stage: "accepted", IOStatus: "none"}, start: start, stageStart: start}
	if len(d.entries) == diagnosticLimit {
		copy(d.entries, d.entries[1:])
		d.entries[len(d.entries)-1] = e
		d.dropped++
	} else {
		d.entries = append(d.entries, e)
	}
	return &requestProgress{owner: d, entry: e}
}

func (b *Broker) RequestDiagnostics() RequestDiagnostics {
	d := b.diagnostics
	s := RequestDiagnostics{Schema: 1, Enabled: d != nil, Requests: []RequestProgress{}}
	if d == nil {
		return s
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	s.Dropped = d.dropped
	now := time.Now()
	for _, e := range d.entries {
		p := e.RequestProgress
		if !p.Finished {
			p.ElapsedMicros = now.Sub(e.start).Microseconds()
			p.StageMicros = now.Sub(e.stageStart).Microseconds()
		}
		s.Requests = append(s.Requests, p)
	}
	return s
}

type requestProgress struct {
	owner *requestDiagnostics
	entry *progressEntry
}

func (p *requestProgress) stage(name string) time.Time {
	if p == nil {
		return time.Time{}
	}
	start := time.Now()
	p.owner.mu.Lock()
	if p.entry.Stage == "accepted" {
		p.entry.ScheduleMicros = start.Sub(p.entry.start).Microseconds()
	}
	p.entry.Stage = name
	p.entry.stageStart = start
	p.owner.mu.Unlock()
	return start
}

func (p *requestProgress) completeStage(name string, start time.Time, err error) {
	if p == nil {
		return
	}
	p.owner.mu.Lock()
	defer p.owner.mu.Unlock()
	elapsed := time.Since(start).Microseconds()
	switch name {
	case "peer":
		p.entry.PeerMicros = elapsed
	case "snapshot":
		p.entry.SnapshotMicros = elapsed
	case "decode":
		p.entry.DecodeMicros = elapsed
	case "action":
		p.entry.ActionMicros = elapsed
	case "write":
		p.entry.WriteMicros += elapsed
		p.entry.WriteCalls++
	}
	// Only wire IO is classified. Identity/snapshot errors and authorization
	// reasons remain outside this diagnostic. First IO failure is retained.
	if err != nil && (name == "decode" || name == "write") && p.entry.IOStatus == "none" {
		var ne net.Error
		switch {
		case errors.As(err, &ne) && ne.Timeout():
			p.entry.IOStatus = "timeout"
		case errors.Is(err, io.EOF), errors.Is(err, net.ErrClosed), errors.Is(err, io.ErrClosedPipe):
			p.entry.IOStatus = "closed"
		default:
			p.entry.IOStatus = "other"
		}
	}
}

func (p *requestProgress) finish() {
	if p == nil {
		return
	}
	p.owner.mu.Lock()
	defer p.owner.mu.Unlock()
	now := time.Now()
	p.entry.ElapsedMicros = now.Sub(p.entry.start).Microseconds()
	p.entry.StageMicros = now.Sub(p.entry.stageStart).Microseconds()
	p.entry.Finished = true
}

type progressWriter struct {
	dst      io.Writer
	progress *requestProgress
}

func (w progressWriter) Write(data []byte) (int, error) {
	// A write is nested within action. Restore that enclosing phase after
	// IO completes: later process/audit work must not be blamed on the socket.
	w.progress.owner.mu.Lock()
	stage, stageStart := w.progress.entry.Stage, w.progress.entry.stageStart
	w.progress.owner.mu.Unlock()
	start := w.progress.stage("write")
	n, err := w.dst.Write(data)
	w.progress.completeStage("write", start, err)
	w.progress.owner.mu.Lock()
	w.progress.entry.Stage, w.progress.entry.stageStart = stage, stageStart
	w.progress.owner.mu.Unlock()
	return n, err
}
