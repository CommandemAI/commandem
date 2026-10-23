package matrixlearning

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInspectionUnsupportedPlatformRefusesWithoutWrites(t *testing.T) {
	if storeSupported() {
		t.Skip("unsupported-platform opposite")
	}
	s := Store{Root: filepath.Join(t.TempDir(), "absent")}
	got := s.Inspect(context.Background())
	if got.State != "unsupported" || got.Complete {
		t.Fatalf("unsupported: %+v", got)
	}
	if _, err := os.Lstat(s.Root); !os.IsNotExist(err) {
		t.Fatal("unsupported inspection created root")
	}
}

func inspectionWrite(t *testing.T, s Store, name string, body []byte) {
	t.Helper()
	if err := os.MkdirAll(s.Root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Root, name), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func inspectionSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		value := fmt.Sprintf("%v:%v:%v", info.Mode(), info.Size(), info.ModTime().UnixNano())
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += ":" + string(raw)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += ":" + target
		}
		result[path] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestInspectionAbsentAndHealthyNoWrites(t *testing.T) {
	s, p, r, d := validStoreFixture(t)
	before := inspectionSnapshot(t, s.Root)
	got := s.Inspect(context.Background())
	if got.State != "absent" || !got.Complete || got.PreparedEnvelopes != 0 {
		t.Fatalf("absent: %+v", got)
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Fatal("absent inspection wrote files")
	}
	for _, e := range []Event{p, r, d} {
		if err := s.Put(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	before = inspectionSnapshot(t, s.Root)
	got = s.Inspect(context.Background())
	if got.State != "available" || !got.Complete || got.SnapshotConsistency != "cooperating_lock" || got.PreparedEnvelopes != 1 || got.ReviewedEnvelopes != 1 || got.DeliveredEnvelopes != 1 || got.ChargedEntries != 3 || got.InvalidEntries != 0 || got.UnsafeEntries != 0 {
		t.Fatalf("healthy: %+v", got)
	}
	if got.LatestPreparedAt == nil || !got.LatestPreparedAt.Equal(p.Prepared.PreparedAt) || got.LatestDeliveredAt == nil || !got.LatestDeliveredAt.Equal(d.Delivery.WrittenAt) {
		t.Fatal("stage timestamps missing")
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Fatal("healthy inspection wrote files")
	}
}

func TestInspectionEnvelopesAreNotLinkedDataset(t *testing.T) {
	s, _, _, d := validStoreFixture(t)
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	inspectionWrite(t, s, eventFilename(d), raw)
	got := s.Inspect(context.Background())
	if got.State != "available" || !got.Complete || got.DeliveredEnvelopes != 1 || got.PreparedEnvelopes != 0 || got.SnapshotConsistency != "best_effort" {
		t.Fatalf("envelope-only: %+v", got)
	}
	if _, err := os.Lstat(filepath.Join(s.Root, ".lock")); !os.IsNotExist(err) {
		t.Fatal("inspection created missing lock")
	}
}

func TestInspectionInvalidRecordsRemainUntouched(t *testing.T) {
	for _, kind := range []string{"malformed", "trailing", "unknown_field", "filename", "digest", "oversize", "partial"} {
		t.Run(kind, func(t *testing.T) {
			s, p, _, _ := validStoreFixture(t)
			raw, _ := json.Marshal(p)
			name := eventFilename(p)
			switch kind {
			case "malformed":
				raw = []byte("private-error-canary")
			case "partial":
				raw = raw[:len(raw)/2]
			case "trailing":
				raw = append(raw, []byte(" {}")...)
			case "unknown_field":
				raw = append([]byte(`{"private-canary":1,`), raw[1:]...)
			case "filename":
				name = "prepared-" + strings.Repeat("a", 64) + ".json"
			case "digest":
				p.ID = digestFixture("wrong")
				raw, _ = json.Marshal(p)
			case "oversize":
				raw = bytes.Repeat([]byte(" "), MaxRecordBytes+1)
			}
			inspectionWrite(t, s, name, raw)
			before := inspectionSnapshot(t, s.Root)
			got := s.Inspect(context.Background())
			if !got.Complete || got.InvalidEntries != 1 || got.PreparedEnvelopes != 0 {
				t.Fatalf("invalid: %+v", got)
			}
			if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
				t.Fatal("inspection repaired/quarantined record")
			}
			encoded, _ := json.Marshal(got)
			if strings.Contains(string(encoded), "canary") || strings.Contains(string(encoded), s.Root) {
				t.Fatal("inspection leaked raw contents/path")
			}
		})
	}
}

func TestInspectionCountsAndCapacityBoundaries(t *testing.T) {
	for _, count := range []int{MaxStoreRecords, MaxStoreRecords + 1, MaxStoreRecords + 3} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			s, _, _, _ := validStoreFixture(t)
			for i := 0; i < count; i++ {
				inspectionWrite(t, s, fmt.Sprintf("other-%03d", i), nil)
			}
			// The writer's two uncharged entries must fit beside the exact cap.
			inspectionWrite(t, s, ".lock", nil)
			if err := os.Mkdir(filepath.Join(s.Root, "quarantine"), 0o700); err != nil {
				t.Fatal(err)
			}
			got := s.Inspect(context.Background())
			if count == MaxStoreRecords {
				if !got.Complete || got.State != "available" || got.ChargedEntries != count || got.OtherEntries != count {
					t.Fatalf("exact cap: %+v", got)
				}
			} else if got.Complete || got.State != "incomplete" {
				t.Fatalf("overflow: %+v", got)
			}
		})
	}
	s, _, _, _ := validStoreFixture(t)
	inspectionWrite(t, s, ".pending-private-canary", []byte("partial"))
	inspectionWrite(t, s, "other-private-canary", []byte("other"))
	got := s.Inspect(context.Background())
	if got.PendingEntries != 1 || got.OtherEntries != 1 || got.ChargedEntries != 2 || got.ObservedRegularBytes != 12 {
		t.Fatalf("counts: %+v", got)
	}
}

func TestInspectionDecodeBudgetAndCancellation(t *testing.T) {
	s, p, _, _ := validStoreFixture(t)
	writePadded := func(i int) {
		op := cloneOpportunity(*p.Prepared)
		op.TransitionHash = digestFixture(fmt.Sprint("budget-", i))
		op.ID = ""
		event, err := NewPreparedEvent(op)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, bytes.Repeat([]byte(" "), MaxRecordBytes-len(raw))...)
		inspectionWrite(t, s, eventFilename(event), raw)
	}
	for i := 0; i < 8; i++ {
		writePadded(i)
	}
	before := inspectionSnapshot(t, s.Root)
	got := s.Inspect(context.Background())
	if !got.Complete || got.DecodedBytes != MaxInspectionDecodeBytes || got.PreparedEnvelopes != 8 || got.InvalidEntries != 0 {
		t.Fatalf("exact budget: %+v", got)
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Fatal("exact budget inspection changed store")
	}
	writePadded(8)
	before = inspectionSnapshot(t, s.Root)
	got = s.Inspect(context.Background())
	if got.Complete || got.State != "incomplete" || got.DecodedBytes > MaxInspectionDecodeBytes || got.Reason != "decode_budget_exhausted" {
		t.Fatalf("budget overflow: %+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got = s.Inspect(ctx)
	if got.Complete || got.State != "incomplete" || got.Reason != "context_canceled" {
		t.Fatalf("cancel: %+v", got)
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Fatal("budget/canceled inspection changed store")
	}
}

func TestInspectionQuarantineMetadataBoundaries(t *testing.T) {
	for _, count := range []int{MaxQuarantineRecords, MaxQuarantineRecords + 1} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			s, _, _, _ := validStoreFixture(t)
			if err := os.MkdirAll(filepath.Join(s.Root, "quarantine"), 0o700); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < count; i++ {
				inspectionWrite(t, Store{Root: filepath.Join(s.Root, "quarantine")}, fmt.Sprint(i), []byte("not decoded"))
			}
			before := inspectionSnapshot(t, s.Root)
			got := s.Inspect(context.Background())
			if got.QuarantineEntries != count || got.DecodedBytes != 0 || got.InvalidEntries != 0 {
				t.Fatalf("quarantine: %+v", got)
			}
			if (count == MaxQuarantineRecords) != got.Complete {
				t.Fatalf("quarantine capacity: %+v", got)
			}
			if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
				t.Fatal("quarantine inspection changed metadata")
			}
		})
	}
}
