package matrixlearning

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/support"
)

// UsefulnessStore uses a separate namespace and closed record type. Its low-
// level owned-descriptor primitives are shared; the old capture Event schema,
// stage writer and capacity are unchanged. The parent must already exist.
type UsefulnessStore struct{ Root string }

var errUsefulnessInspectionBudget = errors.New("matrix usefulness: inspection decode budget exhausted")

func (s UsefulnessStore) readRecord(ctx context.Context, dir *os.File, name string, quarantine bool, budget int64, charged *int64) (record UsefulnessRecord, resultErr error) {
	if err := storeContext(ctx); err != nil {
		return record, err
	}
	file, err := storeOpenAt(dir, name, os.O_RDONLY, 0)
	if err != nil {
		if os.IsNotExist(err) {
			return record, ErrPreparedMissing
		}
		return record, ErrStoreRefused
	}
	defer func() {
		if file.Close() != nil && resultErr == nil {
			record = UsefulnessRecord{}
			resultErr = ErrStoreRefused
		}
	}()
	info, err := file.Stat()
	if err != nil || !storePrivateRegular(info) {
		return record, ErrStoreRefused
	}
	corrupt := func() (UsefulnessRecord, error) {
		if quarantine {
			if err := (Store{Root: s.Root}).quarantine(ctx, dir, name, info); err != nil {
				return UsefulnessRecord{}, err
			}
		}
		return UsefulnessRecord{}, ErrStoreCorrupt
	}
	if info.Size() < 0 || info.Size() > MaxUsefulnessRecordBytes {
		return corrupt()
	}
	if info.Size() > budget {
		return record, errUsefulnessInspectionBudget
	}
	readLimit := info.Size() + 1
	if readLimit > budget {
		readLimit = budget
	}
	body, err := io.ReadAll(io.LimitReader(file, readLimit))
	if charged != nil {
		*charged += int64(len(body))
	}
	if err != nil {
		return record, ErrStoreRefused
	}
	if !inspectStableFile(dir, file, name, info) {
		return record, ErrStoreRefused
	}
	if int64(len(body)) != info.Size() {
		return corrupt()
	}
	if err := storeContext(ctx); err != nil {
		return record, err
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var trailing any
	if decoder.Decode(&record) != nil || decoder.Decode(&trailing) != io.EOF || record.Validate() != nil || usefulnessFilename(record) != name {
		return corrupt()
	}
	return record, nil
}

func (s UsefulnessStore) Put(ctx context.Context, r UsefulnessRecord) (resultErr error) {
	if err := storeContext(ctx); err != nil {
		return err
	}
	if r.Validate() != nil {
		return ErrStoreRefused
	}
	body, err := json.Marshal(r)
	if err != nil {
		return ErrStoreRefused
	}
	body = append(body, '\n')
	if len(body) > MaxUsefulnessRecordBytes {
		return ErrStoreCapacity
	}
	dir, lock, err := (Store{Root: s.Root}).locked(ctx, true)
	if err != nil {
		return err
	}
	defer func() {
		if err := closeStore(dir, lock); err != nil && resultErr == nil {
			resultErr = err
		}
	}()
	name := usefulnessFilename(r)
	prior, err := s.readRecord(ctx, dir, name, true, MaxUsefulnessRecordBytes, nil)
	if err == nil {
		if prior.ID == r.ID {
			return nil
		}
		return ErrStoreConflict
	}
	if !errors.Is(err, ErrPreparedMissing) {
		return err
	}
	names, err := dir.Readdirnames(MaxUsefulnessRecords + 3)
	if err != nil && err != io.EOF {
		return ErrStoreRefused
	}
	count := 0
	for _, n := range names {
		if n != ".lock" && n != "quarantine" {
			count++
		}
	}
	if count >= MaxUsefulnessRecords {
		return ErrStoreCapacity
	}
	if err := storeContext(ctx); err != nil {
		return err
	}
	if support.GuardTestWrite(filepath.Join(s.Root, name)) != nil {
		return ErrStoreRefused
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return ErrStoreRefused
	}
	temporary := ".pending-" + hex.EncodeToString(random[:])
	file, err := storeOpenAt(dir, temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ErrStoreRefused
	}
	defer func() {
		if storeUnlinkAt(dir, temporary) != nil && resultErr == nil {
			resultErr = ErrStoreRefused
		}
	}()
	if err := storeContext(ctx); err != nil {
		_ = file.Close()
		return err
	}
	n, writeErr := file.Write(body)
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil || n != len(body) || syncErr != nil || closeErr != nil {
		return ErrStoreRefused
	}
	if err := storeContext(ctx); err != nil {
		return err
	}
	if storeLinkAt(dir, temporary, dir, name) != nil {
		return ErrStoreConflict
	}
	if dir.Sync() != nil {
		return ErrStoreRefused
	}
	return nil
}

const MaxUsefulnessInspectionBytes int64 = 8 << 20

type UsefulnessCounts struct {
	RetainedObservations int `json:"retained_observations"`
	Useful               int `json:"useful"`
	Distracting          int `json:"distracting"`
	Stale                int `json:"stale"`
	DistinctScopes       int `json:"distinct_scopes"`
	ReratedScopes        int `json:"rerated_scopes"`
}

type UsefulnessInspection struct {
	SchemaVersion        int               `json:"schema_version"`
	Target               string            `json:"target"`
	State                string            `json:"state"`
	Reason               string            `json:"reason,omitempty"`
	Complete             bool              `json:"complete"`
	SnapshotConsistency  string            `json:"snapshot_consistency"`
	ObservationOnly      bool              `json:"observation_only"`
	NonexhaustiveHistory bool              `json:"nonexhaustive_history"`
	TrainingDataset      bool              `json:"training_dataset"`
	CurrentRatingState   bool              `json:"current_rating_state"`
	MaxRecordBytes       int               `json:"max_record_bytes"`
	MaxStoreRecords      int               `json:"max_store_records"`
	MaxQuarantineRecords int               `json:"max_quarantine_records"`
	DecodeBudgetBytes    int64             `json:"decode_budget_bytes"`
	ChargedEntries       int               `json:"charged_entries"`
	PendingEntries       int               `json:"pending_entries"`
	OtherEntries         int               `json:"other_entries"`
	InvalidRecords       int               `json:"invalid_records"`
	UnsafeEntries        int               `json:"unsafe_entries"`
	QuarantineEntries    int               `json:"quarantine_entries"`
	DecodedBytes         int64             `json:"decoded_bytes"`
	Counts               *UsefulnessCounts `json:"counts,omitempty"`
}

// Inspect never creates a lock/store or quarantines corruption. Its counters
// describe admitted retained observations, never authoritative latest feedback,
// complete history, training readiness or serving state. No raw identities or
// records appear in this report. Filesystem checkpoints are not syscall deadlines.
func (s UsefulnessStore) Inspect(ctx context.Context) (out UsefulnessInspection) {
	out = UsefulnessInspection{SchemaVersion: UsefulnessSchemaVersion, Target: TargetBridgeUsefulness, State: "refused", SnapshotConsistency: "best_effort", ObservationOnly: true, NonexhaustiveHistory: true,
		MaxRecordBytes: MaxUsefulnessRecordBytes, MaxStoreRecords: MaxUsefulnessRecords, MaxQuarantineRecords: MaxUsefulnessQuarantineRecords, DecodeBudgetBytes: MaxUsefulnessInspectionBytes}
	var records []UsefulnessRecord
	defer func() {
		if ctx == nil || ctx.Err() != nil || !out.Complete || out.State != "available" || out.SnapshotConsistency != "cooperating_lock" {
			out.Counts = nil
			return
		}
		counts := UsefulnessCounts{}
		scopes := map[string]map[string]bool{}
		for _, r := range records {
			counts.RetainedObservations++
			switch r.Rating.Outcome {
			case UsefulnessUseful:
				counts.Useful++
			case UsefulnessDistracting:
				counts.Distracting++
			case UsefulnessStale:
				counts.Stale++
			}
			if scopes[r.Rating.ScopeHash] == nil {
				scopes[r.Rating.ScopeHash] = map[string]bool{}
			}
			scopes[r.Rating.ScopeHash][r.Rating.RatingHash] = true
		}
		counts.DistinctScopes = len(scopes)
		for _, versions := range scopes {
			if len(versions) > 1 {
				counts.ReratedScopes++
			}
		}
		out.Counts = &counts
	}()
	fail := func(state, reason string) UsefulnessInspection {
		out.State, out.Reason, out.Complete = state, reason, false
		return out
	}
	if ctx == nil {
		return fail("refused", "context_unavailable")
	}
	if ctx.Err() != nil {
		return fail("incomplete", "context_canceled")
	}
	if !storeSupported() {
		return fail("unsupported", "platform_unsupported")
	}
	if !filepath.IsAbs(s.Root) || filepath.Clean(s.Root) != s.Root {
		return fail("refused", "unsafe_root")
	}
	before, err := os.Lstat(s.Root)
	if os.IsNotExist(err) {
		out.State, out.Complete = "absent", true
		return out
	}
	if err != nil || !storePrivateDirectory(before) {
		return fail("refused", "unsafe_root")
	}
	dir, err := storeOpenRoot(s.Root)
	if err != nil {
		return fail("refused", "root_unavailable")
	}
	defer func() {
		if dir.Close() != nil {
			out.State, out.Reason, out.Complete = "incomplete", "close_unavailable", false
		}
	}()
	info, err := dir.Stat()
	if err != nil || !storePrivateDirectory(info) || !os.SameFile(before, info) {
		return fail("refused", "root_changed")
	}
	lock, err := storeOpenAt(dir, ".lock", os.O_RDONLY, 0)
	if err == nil {
		defer func() {
			if lock.Close() != nil {
				out.State, out.Reason, out.Complete = "incomplete", "close_unavailable", false
			}
		}()
		li, e := lock.Stat()
		if e != nil || !storePrivateRegular(li) || !sameStoreEntry(dir, ".lock", li) {
			return fail("refused", "unsafe_lock")
		}
		if e := storeTryReadLock(lock); e != nil {
			if errors.Is(e, ErrStoreBusy) {
				return fail("busy", "writer_active")
			}
			return fail("refused", "lock_unavailable")
		}
		defer func() {
			if storeUnlock(lock) != nil {
				out.State, out.Reason, out.Complete = "incomplete", "unlock_unavailable", false
			}
		}()
		out.SnapshotConsistency = "cooperating_lock"
	} else if !os.IsNotExist(err) {
		return fail("refused", "unsafe_lock")
	}
	names, err := dir.Readdirnames(MaxUsefulnessRecords + 3)
	if err != nil && err != io.EOF {
		return fail("incomplete", "listing_unavailable")
	}
	if len(names) >= MaxUsefulnessRecords+3 {
		return fail("incomplete", "listing_budget_exhausted")
	}
	for _, name := range names {
		if ctx.Err() != nil {
			return fail("incomplete", "context_canceled")
		}
		if name == ".lock" {
			continue
		}
		if name == "quarantine" {
			capture := Inspection{}
			reason := inspectQuarantine(ctx, dir, &capture)
			// Preserve every observed quarantine counter even if cleanup/refusal
			// prevents evaluating retained record counts. UnsafeEntries covers the
			// inspected namespace, including children of the quarantine directory.
			out.QuarantineEntries = capture.QuarantineEntries
			out.UnsafeEntries += capture.UnsafeEntries
			if reason != "" {
				return fail("incomplete", reason)
			}
			continue
		}
		out.ChargedEntries++
		if strings.HasPrefix(name, ".pending-") {
			out.PendingEntries++
			continue
		}
		if !strings.HasPrefix(name, "usefulness-") || !strings.HasSuffix(name, ".json") {
			out.OtherEntries++
			continue
		}
		record, e := s.readRecord(ctx, dir, name, false, MaxUsefulnessInspectionBytes-out.DecodedBytes, &out.DecodedBytes)
		if errors.Is(e, errUsefulnessInspectionBudget) {
			return fail("incomplete", "decode_budget_exhausted")
		}
		if errors.Is(e, ErrStoreCorrupt) {
			out.InvalidRecords++
			continue
		}
		if errors.Is(e, ErrStoreRefused) {
			out.UnsafeEntries++
			continue
		}
		if e != nil {
			return fail("incomplete", "record_unavailable")
		}
		records = append(records, record)
	}
	if out.ChargedEntries > MaxUsefulnessRecords {
		return fail("incomplete", "store_capacity_exceeded")
	}
	after, e := os.Lstat(s.Root)
	fdAfter, fe := dir.Stat()
	if e != nil || fe != nil || !storePrivateDirectory(after) || !os.SameFile(info, after) || !info.ModTime().Equal(fdAfter.ModTime()) {
		return fail("incomplete", "root_changed")
	}
	out.State, out.Complete = "available", true
	return out
}
