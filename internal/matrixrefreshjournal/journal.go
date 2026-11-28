// Package matrixrefreshjournal retains bounded, content-free observations of
// completed Matrix refresh attempts. Missing observations do not prove that no
// attempt ran: contention, process exit and filesystem failures can lose rows.
package matrixrefreshjournal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

const (
	SchemaVersion     = 1
	MaxRecordBytes    = 1024
	MaxSegmentBytes   = 256 << 10
	MaxSegmentRecords = 512
	MaxSegments       = 2
)

// Counts contains measurements already made by the refresh, never identities.
type Counts struct {
	RootsScanned     int `json:"roots_scanned"`
	FilesScanned     int `json:"files_scanned"`
	TranscriptParses int `json:"transcript_parses"`
	Nodes            int `json:"nodes"`
	Edges            int `json:"edges"`
	Evidence         int `json:"evidence"`
	Projects         int `json:"projects"`
	IndexEntries     int `json:"index_entries"`
	IndexDeletes     int `json:"index_deletes"`
	IndexTombstones  int `json:"index_tombstones"`
	FeatureHits      int `json:"feature_hits"`
	FeatureMisses    int `json:"feature_misses"`
	EmbeddingHits    int `json:"embedding_hits"`
	EmbeddingMisses  int `json:"embedding_misses"`
}

// Record is one terminal observation, not a durable attempt-start receipt.
// Every string is a closed category; callers must not insert raw errors or IDs.
type Record struct {
	SchemaVersion         int       `json:"schema_version"`
	StartedAt             time.Time `json:"started_at"`
	EndedAt               time.Time `json:"ended_at"`
	DurationMS            int64     `json:"duration_ms"`
	Scope                 string    `json:"scope"`
	Caller                string    `json:"caller"`
	Origin                string    `json:"origin"`
	Coverage              string    `json:"coverage"`
	GraphResult           string    `json:"graph_result"`
	Reason                string    `json:"reason"`
	ErrorClass            string    `json:"error_class"`
	InventoryPublication  string    `json:"inventory_publication"`
	ProjectionPublication string    `json:"projection_publication"`
	Counts                Counts    `json:"counts"`
	Truncated             bool      `json:"truncated"`
}

type Store struct{ Root string }

// AppendError never wraps a path or underlying filesystem error. After an
// attempted write, an error cannot establish whether the observation persisted.
type AppendError struct {
	Code            string
	MayHaveAppended bool
}

func (e *AppendError) Error() string {
	code := e.Code
	switch code {
	case "invalid_record", "context_unavailable", "context_canceled", "unsupported", "busy", "refused", "capacity", "read", "rotation", "write", "changed", "close":
	default:
		code = "refused"
	}
	return "Matrix refresh journal: " + code
}

func appendError(code string, attempted bool) error {
	return &AppendError{Code: code, MayHaveAppended: attempted}
}

func member(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}

func validRecord(r Record) bool {
	if r.SchemaVersion != SchemaVersion || r.StartedAt.IsZero() || r.EndedAt.IsZero() || r.EndedAt.Before(r.StartedAt) || r.DurationMS < 0 {
		return false
	}
	if !member(r.Scope, "global", "project") || !member(r.Caller, "graph_all", "graph_project", "label_queue", "label_batch", "review_pack", "label_pair_identity") || !member(r.Origin, "unknown", "reader_planner", "reader_bridge", "reader_sessions") || r.Coverage != "partial_unknown" || !member(r.GraphResult, "returned", "failed") {
		return false
	}
	if !member(r.Reason, "none", "registry_unavailable", "no_projects", "profile_inventory_unavailable", "index_lock_unavailable", "index_lock_not_acquired", "provider_root_inaccessible", "provider_root_unavailable", "provider_inventory_failed", "index_save_failed", "projection_lock_not_acquired", "projection_lock_unavailable", "projection_inventory_mismatch", "projection_save_failed", "unclassified") {
		return false
	}
	if !member(r.ErrorClass, "none_observed", "unavailable", "invalid", "io", "unknown", "cancelled", "deadline") || !member(r.InventoryPublication, "not_applicable", "not_attempted", "published", "retained_previous", "failed", "disabled") || !member(r.ProjectionPublication, "not_applicable", "not_attempted", "published", "lock_not_acquired", "inventory_mismatch", "failed", "disabled") {
		return false
	}
	c := r.Counts
	return c.RootsScanned >= 0 && c.FilesScanned >= 0 && c.TranscriptParses >= 0 && c.Nodes >= 0 && c.Edges >= 0 && c.Evidence >= 0 && c.Projects >= 0 && c.IndexEntries >= 0 && c.IndexDeletes >= 0 && c.IndexTombstones >= 0 && c.FeatureHits >= 0 && c.FeatureMisses >= 0 && c.EmbeddingHits >= 0 && c.EmbeddingMisses >= 0
}

func marshalRecord(r Record) ([]byte, error) {
	if !validRecord(r) {
		return nil, appendError("invalid_record", false)
	}
	r.StartedAt, r.EndedAt = r.StartedAt.UTC(), r.EndedAt.UTC()
	b, err := json.Marshal(r)
	if err != nil || len(b) > MaxRecordBytes {
		return nil, appendError("invalid_record", false)
	}
	return b, nil
}

func decodeRecord(b []byte) (Record, bool) {
	var r Record
	if len(b) == 0 || len(b) > MaxRecordBytes {
		return r, false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || !validRecord(r) {
		return Record{}, false
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return Record{}, false
	}
	return r, true
}

func contextCode(ctx context.Context) string {
	if ctx == nil {
		return "context_unavailable"
	}
	if ctx.Err() != nil {
		return "context_canceled"
	}
	return ""
}

// These per-call helpers make uncertain writes/teardown testable without a
// package-global filesystem hook or replacing the production storage path.
func writeLine(w io.Writer, line []byte) error {
	n, err := w.Write(line)
	if err != nil || n != len(line) {
		return appendError("write", true)
	}
	return nil
}
func closeAppend(c io.Closer, resultErr *error, attempted bool) {
	if c.Close() != nil && *resultErr == nil {
		*resultErr = appendError("close", attempted)
	}
}

func validRoot(root string) bool {
	return filepath.IsAbs(root) && filepath.Clean(root) == root && root != string(filepath.Separator)
}

var errUnavailable = errors.New("journal unavailable")
var errBusy = errors.New("journal busy")

func sameEntry(dir *os.File, name string, expected os.FileInfo) bool {
	f, err := openAt(dir, name, os.O_RDONLY, 0)
	if err != nil {
		return false
	}
	info, statErr := f.Stat()
	closeErr := f.Close()
	return statErr == nil && closeErr == nil && privateRegular(info) && os.SameFile(info, expected)
}

func rootUnchanged(root string, dir *os.File) bool {
	opened, err := dir.Stat()
	current, e := os.Lstat(root)
	return err == nil && e == nil && privateDirectory(current) && os.SameFile(opened, current)
}

type segment struct {
	exists  bool
	info    os.FileInfo
	data    []byte
	rows    int
	partial bool
}

// readSegment uses a fixed upper bound before allocation and a sentinel byte.
// The shared/exclusive stable lock serializes cooperating access, not attackers.
func readSegment(dir *os.File, name string) (out segment, code string) {
	f, err := openAt(dir, name, os.O_RDONLY, 0)
	if os.IsNotExist(err) {
		return out, ""
	}
	if err != nil {
		return out, "refused"
	}
	defer func() {
		if f.Close() != nil && code == "" {
			code = "close"
		}
	}()
	info, err := f.Stat()
	if err != nil || !privateRegular(info) || !sameEntry(dir, name, info) {
		return out, "refused"
	}
	out.exists, out.info = true, info
	if info.Size() < 0 || info.Size() > MaxSegmentBytes {
		return out, "capacity"
	}
	out.data, err = io.ReadAll(io.LimitReader(f, MaxSegmentBytes+1))
	if err != nil {
		return out, "read"
	}
	if len(out.data) > MaxSegmentBytes {
		return out, "capacity"
	}
	after, err := f.Stat()
	if err != nil || after.Size() != int64(len(out.data)) || info.Size() != after.Size() || !os.SameFile(info, after) || !sameEntry(dir, name, after) {
		return out, "changed"
	}
	out.rows = bytes.Count(out.data, []byte{'\n'})
	out.partial = len(out.data) > 0 && out.data[len(out.data)-1] != '\n'
	if out.rows > MaxSegmentRecords {
		return out, "capacity"
	}
	return out, ""
}

func openLock(dir *os.File, create bool) (*os.File, string) {
	flags := os.O_RDONLY
	if create {
		flags = os.O_RDWR | os.O_CREATE
	}
	f, err := openAt(dir, ".lock", flags, 0600)
	if os.IsNotExist(err) {
		return nil, "missing_lock"
	}
	if err != nil {
		return nil, "refused"
	}
	info, err := f.Stat()
	if err != nil || !privateRegular(info) || !sameEntry(dir, ".lock", info) {
		_ = f.Close()
		return nil, "refused"
	}
	if err := tryLock(f, !create); err != nil {
		_ = f.Close()
		if errors.Is(err, errBusy) {
			return nil, "busy"
		}
		return nil, "refused"
	}
	if !sameEntry(dir, ".lock", info) {
		_ = unlock(f)
		_ = f.Close()
		return nil, "refused"
	}
	return f, ""
}

// Append never changes a refresh result. Its caller must treat this separately
// as best-effort telemetry. The parent must already exist; only this private
// directory and its three fixed leaves may be created. No fsync/power-loss
// durability is claimed. Byte bounds and nonblocking flock are not time bounds
// for regular-file syscalls; this synchronous observation adds filesystem work.
func (s Store) Append(ctx context.Context, r Record) (resultErr error) {
	if code := contextCode(ctx); code != "" {
		return appendError(code, false)
	}
	b, err := marshalRecord(r)
	if err != nil {
		return err
	}
	if !supported() {
		return appendError("unsupported", false)
	}
	if !validRoot(s.Root) || support.GuardTestWrite(s.Root) != nil {
		return appendError("refused", false)
	}
	dir, err := openRoot(s.Root, true)
	if err != nil {
		return appendError("refused", false)
	}
	attempted := false
	defer func() { closeAppend(dir, &resultErr, attempted) }()
	lock, code := openLock(dir, true)
	if code != "" {
		return appendError(code, false)
	}
	defer func() {
		u, c := unlock(lock), lock.Close()
		if (u != nil || c != nil) && resultErr == nil {
			resultErr = appendError("close", attempted)
		}
	}()
	if code := contextCode(ctx); code != "" {
		return appendError(code, false)
	}
	current, code := readSegment(dir, "current.jsonl")
	if code != "" {
		return appendError(code, false)
	}
	previous, code := readSegment(dir, "previous.jsonl")
	if code != "" {
		return appendError(code, false)
	}
	line := append(b, '\n')
	rotate := current.exists && (current.partial || current.rows+1 > MaxSegmentRecords || len(current.data)+len(line) > MaxSegmentBytes)
	if code := contextCode(ctx); code != "" {
		return appendError(code, false)
	}
	if !rootUnchanged(s.Root, dir) {
		return appendError("changed", false)
	}
	if rotate {
		if !sameEntry(dir, "current.jsonl", current.info) || (previous.exists && !sameEntry(dir, "previous.jsonl", previous.info)) {
			return appendError("changed", false)
		}
		if renameAt(dir, "current.jsonl", "previous.jsonl") != nil || !sameEntry(dir, "previous.jsonl", current.info) {
			return appendError("rotation", false)
		}
		current = segment{}
	}
	flags := os.O_WRONLY | os.O_APPEND
	if !current.exists {
		flags |= os.O_CREATE | os.O_EXCL
	}
	f, err := openAt(dir, "current.jsonl", flags, 0600)
	if err != nil {
		return appendError("refused", false)
	}
	defer func() { closeAppend(f, &resultErr, attempted) }()
	info, err := f.Stat()
	if err != nil || !privateRegular(info) || !sameEntry(dir, "current.jsonl", info) || (current.exists && !os.SameFile(info, current.info)) || info.Size() != int64(len(current.data)) {
		return appendError("changed", false)
	}
	if code := contextCode(ctx); code != "" {
		return appendError(code, false)
	}
	attempted = true
	if err := writeLine(f, line); err != nil {
		return err
	}
	after, err := f.Stat()
	if err != nil || after.Size() != info.Size()+int64(len(line)) || !sameEntry(dir, "current.jsonl", after) || !rootUnchanged(s.Root, dir) {
		return appendError("changed", true)
	}
	if code := contextCode(ctx); code != "" {
		return appendError(code, true)
	}
	return nil
}

// Complete means the fixed, bounded namespace and its complete rows passed
// inspection. It never means all refresh attempts are represented or inventory
// coverage is complete. Incomplete observations retain sanitized valid counts
// and latest records. No raw list is exported. Descriptor checks do not certify
// containment of all ancestors or
// prevent hostile namespace races by another process with the same permissions.
type Inspection struct {
	SchemaVersion       int     `json:"schema_version"`
	ReadState           string  `json:"read_state"`
	Reason              string  `json:"reason,omitempty"`
	Exhaustive          bool    `json:"exhaustive"`
	Complete            bool    `json:"complete"`
	SnapshotConsistency string  `json:"snapshot_consistency"`
	RecordsRead         int     `json:"records_read"`
	ValidRecords        int     `json:"valid_records"`
	InvalidRecords      int     `json:"invalid_records"`
	PartialTailSegments int     `json:"partial_tail_segments"`
	ObservedBytes       int64   `json:"observed_bytes"`
	MaxRecordBytes      int     `json:"max_record_bytes"`
	MaxSegmentBytes     int     `json:"max_segment_bytes"`
	MaxSegmentRecords   int     `json:"max_segment_records"`
	MaxSegments         int     `json:"max_segments"`
	LastGlobal          *Record `json:"last_global,omitempty"`
	LastProject         *Record `json:"last_project,omitempty"`
}

// Inspect never creates, migrates, rotates or repairs anything. It opens only
// the three fixed leaves, and takes an existing shared/nonblocking lock. Missing
// observations cannot establish whether a refresh was attempted or completed.
func Inspect(root string) (out Inspection) {
	out = Inspection{SchemaVersion: SchemaVersion, ReadState: "refused", SnapshotConsistency: "not_evaluated", MaxRecordBytes: MaxRecordBytes, MaxSegmentBytes: MaxSegmentBytes, MaxSegmentRecords: MaxSegmentRecords, MaxSegments: MaxSegments}
	if !supported() {
		out.ReadState, out.Reason = "unsupported", "platform_unsupported"
		return out
	}
	if !validRoot(root) {
		out.Reason = "unsafe_root"
		return out
	}
	dir, err := openRoot(root, false)
	if os.IsNotExist(err) {
		out.ReadState, out.Complete = "absent", true
		return out
	}
	if err != nil {
		out.Reason = "root_unavailable"
		return out
	}
	defer func() {
		if dir.Close() != nil {
			out.ReadState, out.Reason, out.Complete = "incomplete", "close", false
		}
	}()
	lock, code := openLock(dir, false)
	if code != "" {
		out.Reason = code
		switch code {
		case "missing_lock":
			out.ReadState = "not_evaluated"
		case "busy":
			out.ReadState = "busy"
		}
		return out
	}
	defer func() {
		u, c := unlock(lock), lock.Close()
		if u != nil || c != nil {
			out.ReadState, out.Reason, out.Complete = "incomplete", "close", false
		}
	}()
	out.SnapshotConsistency = "cooperating_lock"
	for _, name := range []string{"previous.jsonl", "current.jsonl"} {
		s, code := readSegment(dir, name)
		out.ObservedBytes += int64(len(s.data))
		if code != "" {
			out.Reason = code
			if code != "refused" {
				out.ReadState = "incomplete"
			}
			return out
		}
		if s.partial {
			out.PartialTailSegments++
		}
		data := s.data
		for {
			cut := bytes.IndexByte(data, '\n')
			if cut < 0 {
				break
			}
			row := data[:cut]
			data = data[cut+1:]
			out.RecordsRead++
			r, ok := decodeRecord(row)
			if !ok {
				out.InvalidRecords++
				continue
			}
			out.ValidRecords++
			latest := &out.LastGlobal
			if r.Scope == "project" {
				latest = &out.LastProject
			}
			if *latest == nil || !r.EndedAt.Before((*latest).EndedAt) {
				value := r
				*latest = &value
			}
		}
	}
	if !rootUnchanged(root, dir) {
		out.ReadState, out.Reason = "incomplete", "root_changed"
		return out
	}
	out.ReadState, out.Complete = "available", true
	if out.PartialTailSegments > 0 {
		out.ReadState, out.Reason, out.Complete = "incomplete", "partial_tail", false
	} else if out.InvalidRecords > 0 {
		out.ReadState, out.Reason, out.Complete = "incomplete", "invalid_records", false
	}
	return out
}
