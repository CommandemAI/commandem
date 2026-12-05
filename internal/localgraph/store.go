// Package localgraph projects the local, portable graph journal into coherent snapshots.
package localgraph

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	SchemaVersion   = 1
	MaxRecordBytes  = 4096
	MaxRecords      = 100000
	MaxJournalBytes = 64 << 20
)

type NodeKind string

const (
	Theater  NodeKind = "theater"
	Campaign NodeKind = "campaign"
	Mission  NodeKind = "mission"
	Squadron NodeKind = "squadron"
	Lane     NodeKind = "lane"
)

type NodeKey struct {
	Kind      NodeKind `json:"kind"`
	Namespace string   `json:"namespace"`
	ID        string   `json:"id"`
}

type Relation string

const (
	Parent     Relation = "parent"
	Membership Relation = "membership"
)

type Edge struct {
	From     NodeKey  `json:"from"`
	To       NodeKey  `json:"to"`
	Relation Relation `json:"relation"`
	Reason   string   `json:"reason"`
}

type Record struct {
	SchemaVersion  int       `json:"schema_version"`
	ID             string    `json:"id"`
	SourceID       string    `json:"source_id"`
	SourceRevision uint64    `json:"source_revision"`
	ObservedAt     time.Time `json:"observed_at"`
	Node           *NodeKey  `json:"node,omitempty"`
	Edge           *Edge     `json:"edge,omitempty"`
	Delete         bool      `json:"delete,omitempty"`
}

// EdgeEvidence gives consumers typed provenance without embedding source content.
type EdgeEvidence struct {
	Edge
	RecordID       string
	SourceID       string
	SourceRevision uint64
	ObservedAt     time.Time
}

type Snapshot struct {
	Revision uint64
	Nodes    []NodeKey
	Edges    []EdgeEvidence
}

var (
	ErrInvalid           = errors.New("invalid graph record")
	ErrUnsupportedSchema = errors.New("unsupported graph journal schema")
	ErrLimit             = errors.New("graph journal limit exceeded")
	ErrConflict          = errors.New("conflicting graph record")
	ErrUnavailable       = errors.New("graph journal unavailable")
)

type edgeKey struct {
	from     NodeKey
	relation Relation
}

type observedFact struct {
	record Record
	line   int
}

type journal struct {
	seen       map[string][sha256.Size]byte
	nodes      map[NodeKey]observedFact
	edges      map[edgeKey]observedFact
	tombstones map[NodeKey]int
	lines      int
	bytes      int
}

func newJournal() *journal {
	return &journal{
		seen:       make(map[string][sha256.Size]byte),
		nodes:      make(map[NodeKey]observedFact),
		edges:      make(map[edgeKey]observedFact),
		tombstones: make(map[NodeKey]int),
	}
}

// Replay verifies and projects a whole journal. An invalid tail, newer schema,
// or conflicting evidence suppresses the entire result until repaired.
func Replay(r io.Reader) (Snapshot, error) {
	j, err := readJournal(r)
	if err != nil {
		return Snapshot{}, err
	}
	return j.snapshot(), nil
}

func readJournal(r io.Reader) (*journal, error) {
	j := newJournal()
	reader := bufio.NewReaderSize(r, MaxRecordBytes+1)
	for {
		line, err := reader.ReadSlice('\n')
		switch {
		case errors.Is(err, io.EOF) && len(line) == 0:
			return j, nil
		case errors.Is(err, bufio.ErrBufferFull):
			return nil, ErrLimit
		case errors.Is(err, io.EOF):
			return nil, ErrInvalid
		case err != nil:
			return nil, ErrUnavailable
		}
		j.lines++
		j.bytes += len(line)
		if j.lines > MaxRecords || j.bytes > MaxJournalBytes {
			return nil, ErrLimit
		}
		record, err := decodeRecord(line[:len(line)-1])
		if err == nil {
			_, err = j.apply(record)
		}
		if err != nil {
			return nil, fmt.Errorf("graph journal line %d: %w", j.lines, err)
		}
	}
}

func decodeRecord(line []byte) (Record, error) {
	if !utf8.Valid(line) || !uniqueObjectKeys(json.NewDecoder(bytes.NewReader(line)), 0) {
		return Record{}, ErrInvalid
	}
	var header struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(line, &header); err != nil {
		return Record{}, ErrInvalid
	}
	if header.SchemaVersion != SchemaVersion {
		return Record{}, ErrUnsupportedSchema
	}
	d := json.NewDecoder(bytes.NewReader(line))
	d.DisallowUnknownFields()
	var r Record
	if err := d.Decode(&r); err != nil {
		return Record{}, ErrInvalid
	}
	if _, err := d.Token(); err != io.EOF {
		return Record{}, ErrInvalid
	}
	return r, nil
}

// Reject ambiguous duplicate keys, including case variants that encoding/json
// would otherwise decode into the same field. The current schema has only
// objects and scalar fields, so arrays and excess depth are invalid.
func uniqueObjectKeys(d *json.Decoder, depth int) bool {
	if depth > 6 {
		return false
	}
	token, err := d.Token()
	if err != nil {
		return false
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return depth > 0
	}
	if delim != '{' {
		return false
	}
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return false
		}
		name = strings.ToLower(name)
		if seen[name] || !uniqueObjectKeys(d, depth+1) {
			return false
		}
		seen[name] = true
	}
	end, err := d.Token()
	return err == nil && end == json.Delim('}')
}

func validToken(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for i, b := range []byte(s) {
		if b >= 'a' && b <= 'z' || b >= '0' && b <= '9' {
			continue
		}
		if i == 0 || b != '-' && b != '_' && b != '.' {
			return false
		}
	}
	return true
}

func (k NodeKey) valid() bool {
	switch k.Kind {
	case Theater, Campaign, Mission, Squadron, Lane:
		return validToken(k.Namespace) && validToken(k.ID)
	default:
		return false
	}
}

func (edge Edge) valid() bool {
	if !edge.From.valid() || !edge.To.valid() {
		return false
	}
	switch edge.Relation {
	case Parent:
		return (edge.Reason == "registry-hierarchy" || edge.Reason == "verified-binding") &&
			(edge.From.Kind == Campaign && edge.To.Kind == Theater ||
				edge.From.Kind == Mission && edge.To.Kind == Campaign ||
				edge.From.Kind == Squadron && edge.To.Kind == Mission)
	case Membership:
		return edge.Reason == "verified-binding" && edge.From.Kind == Lane && edge.To.Kind == Squadron
	default:
		return false
	}
}

func (r Record) validate() error {
	if r.SchemaVersion != SchemaVersion {
		return ErrUnsupportedSchema
	}
	if !validToken(r.ID) || !validToken(r.SourceID) || r.SourceRevision == 0 || r.ObservedAt.IsZero() ||
		(r.Node == nil) == (r.Edge == nil) {
		return ErrInvalid
	}
	if r.Node != nil && !r.Node.valid() || r.Edge != nil && !r.Edge.valid() {
		return ErrInvalid
	}
	return nil
}

// apply retains the most recent fact per subject from its authoritative
// source. A reassignment uses the same source and a higher source revision.
// Logical record order supplies local snapshot revisions, not fact freshness.
func (j *journal) apply(r Record) (bool, error) {
	if err := r.validate(); err != nil {
		return false, err
	}
	r.ObservedAt = r.ObservedAt.UTC()
	encoded, err := json.Marshal(r)
	if err != nil {
		return false, ErrInvalid
	}
	digest := sha256.Sum256(encoded)
	if prior, seen := j.seen[r.ID]; seen {
		if prior != digest {
			return false, ErrConflict
		}
		return false, nil
	}
	if r.Node != nil {
		current := j.nodes[*r.Node]
		if update, err := replaceFact(current, r); err != nil {
			return false, err
		} else if update {
			j.nodes[*r.Node] = observedFact{r, j.lines}
			if r.Delete {
				j.tombstones[*r.Node] = j.lines
			}
		}
	} else {
		key := edgeKey{r.Edge.From, r.Edge.Relation}
		if update, err := replaceFact(j.edges[key], r); err != nil {
			return false, err
		} else if update {
			if !r.Delete && (!j.present(r.Edge.From) || !j.present(r.Edge.To)) {
				return false, ErrInvalid
			}
			j.edges[key] = observedFact{r, j.lines}
		}
	}
	j.seen[r.ID] = digest
	return true, nil
}

func replaceFact(current observedFact, incoming Record) (bool, error) {
	prior := current.record
	if prior.ID == "" {
		return true, nil
	}
	if prior.SourceID != incoming.SourceID {
		return false, ErrConflict
	}
	if incoming.SourceRevision != prior.SourceRevision {
		return incoming.SourceRevision > prior.SourceRevision, nil
	}
	if prior.Delete != incoming.Delete || prior.Edge != nil && *prior.Edge != *incoming.Edge {
		return false, ErrConflict
	}
	return false, nil
}

func (j *journal) present(key NodeKey) bool {
	state, ok := j.nodes[key]
	return ok && !state.record.Delete
}

func compareKey(a, b NodeKey) int {
	for _, pair := range [][2]string{{string(a.Kind), string(b.Kind)}, {a.Namespace, b.Namespace}, {a.ID, b.ID}} {
		if diff := strings.Compare(pair[0], pair[1]); diff != 0 {
			return diff
		}
	}
	return 0
}

func (j *journal) snapshot() Snapshot {
	snapshot := Snapshot{Revision: uint64(len(j.seen)), Nodes: []NodeKey{}, Edges: []EdgeEvidence{}}
	for key, node := range j.nodes {
		if !node.record.Delete {
			snapshot.Nodes = append(snapshot.Nodes, key)
		}
	}
	for _, edge := range j.edges {
		r := edge.record
		if !r.Delete && j.present(r.Edge.From) && j.present(r.Edge.To) &&
			j.tombstones[r.Edge.From] < edge.line && j.tombstones[r.Edge.To] < edge.line {
			snapshot.Edges = append(snapshot.Edges, EdgeEvidence{
				Edge: *r.Edge, RecordID: r.ID, SourceID: r.SourceID,
				SourceRevision: r.SourceRevision, ObservedAt: r.ObservedAt,
			})
		}
	}
	slices.SortFunc(snapshot.Nodes, compareKey)
	slices.SortFunc(snapshot.Edges, func(a, b EdgeEvidence) int {
		if diff := compareKey(a.From, b.From); diff != 0 {
			return diff
		}
		return strings.Compare(string(a.Relation), string(b.Relation))
	})
	return snapshot
}

// Load is the daemon-facing read entry point. A missing journal is an empty
// graph. Reads of existing journals serialize with Append.
func Load(path string) (Snapshot, error) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return newJournal().snapshot(), nil
	} else if err != nil {
		return Snapshot{}, ErrUnavailable
	}
	release, err := lockJournal(path)
	if err != nil {
		return Snapshot{}, err
	}
	defer release()
	f, err := openJournal(path, os.O_RDONLY)
	if err != nil {
		return Snapshot{}, err
	}
	defer f.Close()
	return Replay(f)
}

// Append records an already-authorized fact under a cross-process lock.
// Replay validates prior bytes before each write so corrupt or newer journals
// stay intact, and a retry of the same record never appends another line.
func Append(path string, record Record) error {
	if err := record.validate(); err != nil {
		return err
	}
	record.ObservedAt = record.ObservedAt.UTC()
	encoded, err := json.Marshal(record)
	if err != nil {
		return ErrInvalid
	}
	if len(encoded) > MaxRecordBytes {
		return ErrLimit
	}
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return ErrUnavailable
	}
	release, err := lockJournal(path)
	if err != nil {
		return err
	}
	defer release()
	j := newJournal()
	f, err := openJournal(path, os.O_RDWR|os.O_APPEND)
	if err == nil {
		defer f.Close()
		j, err = readJournal(f)
		if err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	j.lines++
	changed, err := j.apply(record)
	if err != nil {
		return err
	}
	if !changed {
		if err := f.Sync(); err != nil {
			return ErrUnavailable
		}
		return nil
	}
	if j.lines > MaxRecords || j.bytes+len(encoded)+1 > MaxJournalBytes {
		return ErrLimit
	}
	if f == nil {
		f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return ErrUnavailable
		}
		defer f.Close()
	}
	// Keep the lock and use the checked descriptor through both append and sync.
	if _, err := f.Write(append(encoded, '\n')); err != nil {
		return ErrUnavailable
	}
	if err := f.Sync(); err != nil {
		return ErrUnavailable
	}
	return nil
}

func lockJournal(path string) (func(), error) {
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil || !dir.IsDir() || dir.Mode().Perm()&0077 != 0 {
		return nil, ErrUnavailable
	}
	release, err := store.Lock(path)
	if err != nil {
		return nil, ErrUnavailable
	}
	return release, nil
}

func openJournal(path string, flag int) (*os.File, error) {
	before, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0077 != 0 {
		return nil, ErrUnavailable
	}
	if f, err := os.OpenFile(path, flag, 0); err == nil {
		after, err := f.Stat()
		if err == nil && os.SameFile(before, after) && after.Mode().IsRegular() && after.Mode().Perm()&0077 == 0 {
			return f, nil
		}
		_ = f.Close()
	}
	return nil, ErrUnavailable
}
