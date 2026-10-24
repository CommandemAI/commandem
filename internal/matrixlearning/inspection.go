package matrixlearning

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const MaxInspectionDecodeBytes int64 = 8 << 20

// Inspection preserves stage-valid envelope counts and separately observes
// retained reference consistency. Neither admits training examples. Complete
// means the bounded namespace was inspected, not that its contents are healthy.
// Incomplete counts describe only observed entries; best-effort inspection does
// not establish an atomic current-store count or evaluable link relationships.
type Inspection struct {
	State                string          `json:"state"`
	Complete             bool            `json:"complete"`
	SnapshotConsistency  string          `json:"snapshot_consistency"`
	SchemaVersion        int             `json:"schema_version"`
	Target               string          `json:"target"`
	FeatureRevision      string          `json:"feature_revision"`
	PreparedEnvelopes    int             `json:"prepared_envelopes"`
	ReviewedEnvelopes    int             `json:"reviewed_envelopes"`
	DeliveredEnvelopes   int             `json:"delivered_envelopes"`
	ChargedEntries       int             `json:"charged_entries"`
	PendingEntries       int             `json:"pending_entries"`
	OtherEntries         int             `json:"other_entries"`
	InvalidEntries       int             `json:"invalid_records"`
	UnsafeEntries        int             `json:"unsafe_entries"`
	QuarantineEntries    int             `json:"quarantine_entries"`
	ObservedRegularBytes int64           `json:"observed_regular_bytes"`
	DecodedBytes         int64           `json:"decoded_bytes"`
	MaxRecordBytes       int64           `json:"max_record_bytes"`
	MaxStoreRecords      int             `json:"max_store_records"`
	MaxQuarantineRecords int             `json:"max_quarantine_records"`
	DecodeBudgetBytes    int64           `json:"decode_budget_bytes"`
	ListingBudgetEntries int             `json:"listing_budget_entries"`
	LatestPreparedAt     *time.Time      `json:"latest_prepared_at,omitempty"`
	LatestDeliveredAt    *time.Time      `json:"latest_delivered_at,omitempty"`
	Reason               string          `json:"reason,omitempty"`
	ObservationOnly      bool            `json:"observation_only"`
	LinkIntegrity        InspectionLinks `json:"link_integrity"`
}

// Inspect never creates a store or lock, repairs records, or changes quarantine.
// An existing lock is acquired shared/nonblocking; an absent lock is explicitly
// best effort. Descriptor checks do not certify ancestor containment or hostile
// namespace races. Cancellation checkpoints do not bound filesystem syscall time.
func (s Store) Inspect(ctx context.Context) Inspection { return s.inspect(ctx, nil) }

// InspectionSnapshot exposes no raw events unless the same bounded scan has
// completed its cleanup and admitted coordinated link observations.
// Events are an in-process API, never an additive serialized identity surface.
type InspectionSnapshot struct {
	Inspection Inspection `json:"inspection"`
	Events     []Event    `json:"-"`
}

func (s Store) InspectSnapshot(ctx context.Context) InspectionSnapshot {
	var events []Event
	report := s.inspect(ctx, &events)
	return InspectionSnapshot{Inspection: report, Events: events}
}
func (s Store) inspect(ctx context.Context, eventsOut *[]Event) (out Inspection) {
	out = Inspection{State: "refused", SnapshotConsistency: "best_effort", SchemaVersion: SchemaVersion, ObservationOnly: true,
		Target: TargetOpportunitySelectedDelivered, FeatureRevision: ProductFeatureRevision,
		MaxRecordBytes: MaxRecordBytes, MaxStoreRecords: MaxStoreRecords, MaxQuarantineRecords: MaxQuarantineRecords,
		DecodeBudgetBytes: MaxInspectionDecodeBytes, ListingBudgetEntries: MaxStoreRecords + 3}
	var events []Event
	// Registered first so this runs AFTER every existing unlock/close defer.
	// Cleanup can invalidate Complete; it must also invalidate link counts.
	defer func() {
		finalizeInspectionLinks(ctx, &out, events)
		if eventsOut != nil && out.LinkIntegrity.State == "evaluated" {
			*eventsOut = events
		}
	}()
	fail := func(state, reason string) Inspection {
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
	rootBefore, err := os.Lstat(s.Root)
	if os.IsNotExist(err) {
		out.State, out.Complete = "absent", true
		return out
	}
	if err != nil || !storePrivateDirectory(rootBefore) {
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
	rootInfo, err := dir.Stat()
	if err != nil || !storePrivateDirectory(rootInfo) || !os.SameFile(rootBefore, rootInfo) {
		return fail("refused", "root_changed")
	}
	lock, err := storeOpenAt(dir, ".lock", os.O_RDONLY, 0)
	if err == nil {
		defer func() {
			if lock.Close() != nil {
				out.State, out.Reason, out.Complete = "incomplete", "close_unavailable", false
			}
		}()
		info, statErr := lock.Stat()
		if statErr != nil || !storePrivateRegular(info) || !sameStoreEntry(dir, ".lock", info) {
			return fail("refused", "unsafe_lock")
		}
		if lockErr := storeTryReadLock(lock); lockErr != nil {
			if lockErr == ErrStoreBusy {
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
	if ctx.Err() != nil {
		return fail("incomplete", "context_canceled")
	}
	names, err := dir.Readdirnames(out.ListingBudgetEntries)
	if err != nil && err != io.EOF {
		return fail("incomplete", "listing_unavailable")
	}
	if len(names) >= out.ListingBudgetEntries {
		out.State, out.Reason = "incomplete", "listing_budget_exhausted"
	}
	sort.Strings(names)
	for _, name := range names {
		if ctx.Err() != nil {
			return fail("incomplete", "context_canceled")
		}
		if name == ".lock" {
			continue
		}
		if name == "quarantine" {
			if reason := inspectQuarantine(ctx, dir, &out); reason != "" {
				out.State, out.Reason = "incomplete", reason
			}
			continue
		}
		out.ChargedEntries++
		pending := strings.HasPrefix(name, ".pending-")
		record := strings.HasSuffix(name, ".json") && (strings.HasPrefix(name, "prepared-") || strings.HasPrefix(name, "reviewed-") || strings.HasPrefix(name, "delivered-"))
		if pending {
			out.PendingEntries++
		} else if !record {
			out.OtherEntries++
		}
		file, openErr := storeOpenAt(dir, name, os.O_RDONLY, 0)
		if openErr != nil {
			out.UnsafeEntries++
			if os.IsNotExist(openErr) {
				out.State, out.Reason = "incomplete", "record_changed"
			}
			continue
		}
		info, statErr := file.Stat()
		if statErr != nil || !storePrivateRegular(info) {
			out.UnsafeEntries++
			if file.Close() != nil {
				out.State, out.Reason = "incomplete", "close_unavailable"
			}
			continue
		}
		// The observation is bounded by entry count, not an aggregate-byte quota.
		// Saturation avoids integer overflow on implausibly huge sparse files.
		if info.Size() > 0 {
			if info.Size() > int64(^uint64(0)>>1)-out.ObservedRegularBytes {
				out.ObservedRegularBytes = int64(^uint64(0) >> 1)
			} else {
				out.ObservedRegularBytes += info.Size()
			}
		}
		if !record {
			if !inspectStableFile(dir, file, name, info) {
				out.State, out.Reason = "incomplete", "record_changed"
			}
			if file.Close() != nil {
				out.State, out.Reason = "incomplete", "close_unavailable"
			}
			continue
		}
		if info.Size() < 0 || info.Size() > MaxRecordBytes {
			out.InvalidEntries++
			if !inspectStableFile(dir, file, name, info) {
				out.State, out.Reason = "incomplete", "record_changed"
			}
			if file.Close() != nil {
				out.State, out.Reason = "incomplete", "close_unavailable"
			}
			continue
		}
		if info.Size() > MaxInspectionDecodeBytes-out.DecodedBytes {
			_ = file.Close()
			return fail("incomplete", "decode_budget_exhausted")
		}
		readLimit := info.Size() + 1
		if remaining := MaxInspectionDecodeBytes - out.DecodedBytes; readLimit > remaining {
			readLimit = remaining
		}
		body, readErr := io.ReadAll(io.LimitReader(file, readLimit))
		out.DecodedBytes += int64(len(body))
		stable := inspectStableFile(dir, file, name, info)
		closeErr := file.Close()
		if readErr != nil || closeErr != nil || !stable || int64(len(body)) != info.Size() {
			return fail("incomplete", "record_changed")
		}
		if ctx.Err() != nil {
			return fail("incomplete", "context_canceled")
		}
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		var event Event
		decodeErr := decoder.Decode(&event)
		var trailing any
		if decodeErr != nil || decoder.Decode(&trailing) != io.EOF || event.Validate() != nil || eventFilename(event) != name {
			out.InvalidEntries++
			continue
		}
		switch event.Kind {
		case EventPrepared:
			out.PreparedEnvelopes++
			inspectLatest(&out.LatestPreparedAt, event.Prepared.PreparedAt)
		case EventReviewed:
			out.ReviewedEnvelopes++
		case EventDelivered:
			out.DeliveredEnvelopes++
			inspectLatest(&out.LatestDeliveredAt, event.Delivery.WrittenAt)
		}
		// Retain only the already validated bounded projection, without another
		// scan, open or mutating writer read. Over-capacity inspection remains
		// incomplete and cannot turn this partial projection into link counts.
		if len(events) < MaxStoreRecords {
			events = append(events, event)
		}
	}
	if out.ChargedEntries > MaxStoreRecords {
		out.State, out.Reason = "incomplete", "store_capacity_exceeded"
	}
	rootAfter, err := os.Lstat(s.Root)
	fdAfter, fdErr := dir.Stat()
	if err != nil || fdErr != nil || !os.SameFile(rootInfo, rootAfter) || !storePrivateDirectory(rootAfter) || !rootInfo.ModTime().Equal(fdAfter.ModTime()) {
		return fail("incomplete", "root_changed")
	}
	if out.State == "refused" {
		out.State = "available"
	}
	out.Complete = out.State == "available"
	return out
}

func finalizeInspectionLinks(ctx context.Context, out *Inspection, events []Event) {
	refuse := func(reason string) {
		out.LinkIntegrity = InspectionLinks{State: "not_evaluated", Reason: reason}
	}
	switch {
	case ctx == nil:
		refuse("context_unavailable")
	case ctx.Err() != nil:
		refuse("context_canceled")
	case !out.Complete:
		refuse("snapshot_incomplete")
	case out.State != "available":
		refuse("snapshot_unavailable")
	case out.SnapshotConsistency != "cooperating_lock":
		refuse("snapshot_not_coordinated")
	case out.PreparedEnvelopes+out.ReviewedEnvelopes+out.DeliveredEnvelopes != len(events):
		refuse("projection_incomplete")
	default:
		out.LinkIntegrity = inspectEventLinks(events)
		if ctx.Err() != nil {
			refuse("context_canceled")
		}
	}
}

func inspectStableFile(dir, file *os.File, name string, before os.FileInfo) bool {
	after, err := file.Stat()
	return err == nil && storePrivateRegular(after) && os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime().Equal(after.ModTime()) && sameStoreEntry(dir, name, after)
}

func inspectLatest(slot **time.Time, value time.Time) {
	value = value.UTC()
	if *slot == nil || value.After(**slot) {
		*slot = &value
	}
}

func inspectQuarantine(ctx context.Context, dir *os.File, out *Inspection) (reason string) {
	q, err := storeOpenDirAt(dir, "quarantine")
	if err != nil {
		out.UnsafeEntries++
		return "quarantine_unavailable"
	}
	defer func() {
		if q.Close() != nil {
			reason = "close_unavailable"
		}
	}()
	info, err := q.Stat()
	if err != nil || !storePrivateDirectory(info) {
		out.UnsafeEntries++
		return "quarantine_unsafe"
	}
	names, err := q.Readdirnames(MaxQuarantineRecords + 1)
	if err != nil && err != io.EOF {
		return "quarantine_unavailable"
	}
	out.QuarantineEntries = len(names)
	for _, name := range names {
		if ctx.Err() != nil {
			return "context_canceled"
		}
		file, err := storeOpenAt(q, name, os.O_RDONLY, 0)
		if err != nil {
			out.UnsafeEntries++
			continue
		}
		entry, statErr := file.Stat()
		if statErr != nil || !storePrivateRegular(entry) {
			out.UnsafeEntries++
		} else if !inspectStableFile(q, file, name, entry) {
			_ = file.Close()
			return "quarantine_changed"
		}
		if file.Close() != nil {
			return "close_unavailable"
		}
	}
	after, err := q.Stat()
	current, pathErr := storeOpenDirAt(dir, "quarantine")
	if pathErr != nil {
		return "quarantine_changed"
	}
	pathInfo, statErr := current.Stat()
	closeErr := current.Close()
	if err != nil || statErr != nil || closeErr != nil || !storePrivateDirectory(after) || !os.SameFile(info, pathInfo) || !info.ModTime().Equal(after.ModTime()) {
		return "quarantine_changed"
	}
	if len(names) > MaxQuarantineRecords {
		return "quarantine_capacity_exceeded"
	}
	return ""
}
