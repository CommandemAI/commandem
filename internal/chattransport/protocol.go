// Package chattransport provides an opt-in reconnectable local session kernel.
// It is not wired into the CLI or desktop. A live provider turn surviving an
// app relaunch requires those integrations and separate acceptance evidence.
package chattransport

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"time"
	"unicode/utf8"
)

const Version = 1

const (
	ErrAuth         = "auth"
	ErrScope        = "scope"
	ErrEpoch        = "epoch"
	ErrGeneration   = "generation"
	ErrOwnerUnknown = "owner_unknown"
	ErrOwnerLive    = "owner_live"
	ErrNotSynced    = "not_synced"
	ErrGap          = "event_gap"
	ErrCommandGap   = "command_gap"
	ErrConflict     = "command_conflict"
	ErrOrdinal      = "command_ordinal"
	ErrCapacity     = "capacity"
	ErrStopped      = "stopped"
	ErrFrame        = "frame"
)

type ProtocolError struct {
	Code string `json:"code"`
}

func (e *ProtocolError) Error() string { return "chat transport: " + e.Code }
func problem(code string) error        { return &ProtocolError{Code: code} }

type Scope struct {
	Namespace string `json:"namespace"`
	Project   string `json:"project"`
	Tab       string `json:"tab"`
	Provider  string `json:"provider"`
	Account   string `json:"account"`
	Home      string `json:"home"`
	Privacy   string `json:"privacy"`
}

func (s Scope) valid() bool {
	for _, value := range []string{s.Namespace, s.Project, s.Tab, s.Provider, s.Account, s.Home, s.Privacy} {
		if strings.TrimSpace(value) == "" || len(value) > 256 || !utf8.ValidString(value) {
			return false
		}
	}
	return true
}

type Owner struct {
	PID   int    `json:"pid"`
	Birth string `json:"birth"`
}
type Peer struct {
	UID uint32
	PID int
}
type ProcessState uint8

const (
	ProcessUnknown ProcessState = iota
	ProcessAlive
	ProcessDead
)

type ProcessStatus struct {
	State ProcessState
	Birth string
}

type FileIdentity struct {
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
	UID    uint32 `json:"uid"`
}

type Descriptor struct {
	SocketPath         string       `json:"socket_path"`
	CredentialPath     string       `json:"credential_path"`
	Epoch              string       `json:"epoch"`
	Scope              Scope        `json:"scope"`
	Proxy              Owner        `json:"proxy"`
	UID                uint32       `json:"uid"`
	SocketIdentity     FileIdentity `json:"socket_identity"`
	CredentialIdentity FileIdentity `json:"credential_identity"`
}

type Limits struct {
	FrameBytes      int           `json:"frame_bytes"`
	CommandBytes    int           `json:"command_bytes"`
	EventBytes      int           `json:"event_bytes"`
	JournalBytes    int           `json:"journal_bytes"`
	JournalEvents   int           `json:"journal_events"`
	CommandHistory  int           `json:"command_history"`
	PendingCommands int           `json:"pending_commands"`
	MaxClients      int           `json:"max_clients"`
	LookupTimeout   time.Duration `json:"lookup_timeout"`
	RequestTimeout  time.Duration `json:"request_timeout"`
	DetachedTTL     time.Duration `json:"detached_ttl"`
}

func DefaultLimits() Limits {
	return Limits{FrameBytes: 34 << 20, CommandBytes: 32 << 20, EventBytes: 1 << 20,
		JournalBytes: 8 << 20, JournalEvents: 512, CommandHistory: 128, PendingCommands: 1,
		MaxClients: 4, LookupTimeout: time.Second, RequestTimeout: 5 * time.Second, DetachedTTL: 2 * time.Minute}
}

func (l Limits) normalized() (Limits, error) {
	d := DefaultLimits()
	ints := []*int{&l.FrameBytes, &l.CommandBytes, &l.EventBytes, &l.JournalBytes, &l.JournalEvents, &l.CommandHistory, &l.PendingCommands, &l.MaxClients}
	defaults := []int{d.FrameBytes, d.CommandBytes, d.EventBytes, d.JournalBytes, d.JournalEvents, d.CommandHistory, d.PendingCommands, d.MaxClients}
	for i, value := range ints {
		if *value == 0 {
			*value = defaults[i]
		}
		if *value < 1 {
			return l, problem(ErrCapacity)
		}
	}
	if l.LookupTimeout == 0 {
		l.LookupTimeout = d.LookupTimeout
	}
	if l.RequestTimeout == 0 {
		l.RequestTimeout = d.RequestTimeout
	}
	if l.DetachedTTL == 0 {
		l.DetachedTTL = d.DetachedTTL
	}
	if l.FrameBytes > 64<<20 || l.CommandBytes > 32<<20 || l.EventBytes > l.JournalBytes ||
		l.JournalBytes > 32<<20 || l.JournalEvents > 4096 || l.CommandHistory > 4096 ||
		l.PendingCommands > 64 || l.MaxClients > 64 || l.FrameBytes < l.CommandBytes+4096 ||
		int64(l.CommandBytes)*int64(l.PendingCommands+1) > 64<<20 || int64(l.FrameBytes)*int64(l.MaxClients) > 256<<20 ||
		l.FrameBytes < l.JournalBytes+l.JournalEvents*256+4096 ||
		l.LookupTimeout <= 0 || l.LookupTimeout > 5*time.Second ||
		l.RequestTimeout <= 0 || l.RequestTimeout > time.Minute ||
		l.DetachedTTL <= 0 || l.DetachedTTL > 24*time.Hour {
		return l, problem(ErrCapacity)
	}
	return l, nil
}

type Config struct {
	Directory string
	Scope     Scope
	Session   func(context.Context, io.Reader, io.Writer) error
	Limits    Limits
	// These are trusted local injection seams, never negotiated on the wire.
	// Production defaults verify kernel peer identity and bounded process birth.
	LookupProcess func(context.Context, int) ProcessStatus
	PeerIdentity  func(*net.UnixConn) (Peer, error)
}

type AttachOptions struct {
	ExpectedGeneration uint64
	Offset             uint64
	Credential         []byte
	// Optional trusted seams for testing mutual authentication, not wire data.
	LookupProcess func(context.Context, int) ProcessStatus
	PeerIdentity  func(*net.UnixConn) (Peer, error)
}

type AttachInfo struct {
	Epoch            string `json:"epoch"`
	Generation       uint64 `json:"generation"`
	Barrier          uint64 `json:"barrier"`
	Floor            uint64 `json:"floor"`
	HighWater        uint64 `json:"high_water"`
	CommandHighWater uint64 `json:"command_high_water"`
	CommandFloor     uint64 `json:"command_floor"`
	Owner            Owner  `json:"owner"`
	Limits           Limits `json:"limits"`
	Terminal         bool   `json:"terminal"`
}
type Event struct {
	Sequence uint64          `json:"sequence"`
	Payload  json.RawMessage `json:"payload"`
}
type Receipt struct {
	Ordinal   uint64 `json:"ordinal"`
	Digest    string `json:"digest"`
	Duplicate bool   `json:"duplicate"`
}
type Status struct {
	Generation       uint64
	Owner            Owner
	Detached         bool
	Synced           bool
	HighWater        uint64
	Floor            uint64
	CommandHighWater uint64
	CommandFloor     uint64
	Terminal         bool
}

type frame struct {
	Version    int             `json:"version"`
	Kind       string          `json:"kind"`
	Epoch      string          `json:"epoch,omitempty"`
	Scope      Scope           `json:"scope,omitempty"`
	Credential []byte          `json:"credential,omitempty"`
	Generation uint64          `json:"generation,omitempty"`
	Offset     uint64          `json:"offset,omitempty"`
	Barrier    uint64          `json:"barrier,omitempty"`
	Ordinal    uint64          `json:"ordinal,omitempty"`
	Limit      int             `json:"limit,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	Attach     *AttachInfo     `json:"attach,omitempty"`
	Events     []Event         `json:"events,omitempty"`
	Receipt    *Receipt        `json:"receipt,omitempty"`
	Error      *ProtocolError  `json:"error,omitempty"`
}

func readFrame(reader *bufio.Reader, limit int) (frame, error) {
	var result frame
	var data []byte
	for {
		part, err := reader.ReadSlice('\n')
		if len(data)+len(part) > limit {
			return result, problem(ErrFrame)
		}
		data = append(data, part...)
		if err == nil {
			break
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			if errors.Is(err, io.EOF) && len(data) != 0 {
				err = io.ErrUnexpectedEOF
			}
			return result, err
		}
	}
	if !utf8.Valid(data) {
		return result, problem(ErrFrame)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return result, problem(ErrFrame)
	}
	var trailing any
	if !errors.Is(decoder.Decode(&trailing), io.EOF) {
		return result, problem(ErrFrame)
	}
	if result.Version != Version {
		return result, problem(ErrFrame)
	}
	return result, nil
}

func writeFrame(writer io.Writer, value frame, limit int) error {
	value.Version = Version
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	// HTML escaping could expand an otherwise bounded journal batch sixfold.
	// This local protocol carries JSON, not embedded HTML.
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(value)
	data := encoded.Bytes()
	if err != nil || len(data) > limit {
		return problem(ErrFrame)
	}
	for len(data) > 0 {
		n, err := writer.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func validPayload(payload []byte, limit int) bool {
	trimmed := bytes.TrimSpace(payload)
	return len(payload) <= limit && len(trimmed) > 1 && trimmed[0] == '{' && utf8.Valid(payload) && json.Valid(payload)
}
