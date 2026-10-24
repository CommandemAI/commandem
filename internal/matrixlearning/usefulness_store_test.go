package matrixlearning

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestUsefulnessStoreRetainsObservationsWithoutChoosingLatest(t *testing.T) {
	s, in := usefulnessFixture(t)
	ctx := context.Background()
	original := usefulnessRequireRecord(t, in)
	if s.Put(ctx, original) != nil || s.Put(ctx, original) != nil {
		t.Fatal("healthy idempotent put failed")
	}
	policy := in
	policy.CurrentParticipationHash = digestFixture("still-explicit-new-policy")
	if s.Put(ctx, usefulnessRequireRecord(t, policy)) != nil {
		t.Fatal("policy observation failed")
	}
	rerated := in
	rerated.Rating.Outcome = UsefulnessStale
	rerated.Rating.RatedAt = in.Rating.RatedAt.Add(-time.Hour)
	if s.Put(ctx, usefulnessRequireRecord(t, rerated)) != nil {
		t.Fatal("clock-rollback explicit re-rating failed")
	}
	other := in
	other.Rating.ScopeHash = digestFixture("other-scope")
	other.Rating.Outcome = UsefulnessDistracting
	if s.Put(ctx, usefulnessRequireRecord(t, other)) != nil {
		t.Fatal("other scope failed")
	}
	before := inspectionSnapshot(t, s.Root)
	report := s.Inspect(ctx)
	want := UsefulnessCounts{RetainedObservations: 4, Useful: 2, Distracting: 1, Stale: 1, DistinctScopes: 2, ReratedScopes: 1}
	if report.State != "available" || !report.Complete || report.SnapshotConsistency != "cooperating_lock" || report.Counts == nil || *report.Counts != want {
		t.Fatal("retained counters differ from explicit observations")
	}
	if !report.ObservationOnly || !report.NonexhaustiveHistory || report.TrainingDataset || report.CurrentRatingState {
		t.Error("inspection overclaimed retained evidence")
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Error("inspection wrote state")
	}
	raw, _ := json.Marshal(report)
	for _, forbidden := range []string{original.ID, original.Rating.ScopeHash, "latest", "effective"} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Error("inspection leaked identity or implied latest rating")
		}
	}
	got, err := os.ReadFile(filepath.Join(s.Root, usefulnessFilename(original)))
	if err != nil {
		t.Fatal("stored row absent")
	}
	var decoded UsefulnessRecord
	if json.Unmarshal(got, &decoded) != nil || !reflect.DeepEqual(decoded, original) {
		t.Error("immutable row changed")
	}
}

func TestUsefulnessStoreByteBoundaryAndCorruptionReadOnlyOpposite(t *testing.T) {
	for _, extra := range []int{0, 1} {
		t.Run(fmt.Sprintf("extra_%d", extra), func(t *testing.T) {
			s, in := usefulnessFixture(t)
			r := usefulnessRequireRecord(t, in)
			if s.Put(context.Background(), r) != nil {
				t.Fatal("fixture put failed")
			}
			path := filepath.Join(s.Root, usefulnessFilename(r))
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			padded := append(append([]byte(nil), raw...), bytes.Repeat([]byte(" "), MaxUsefulnessRecordBytes+extra-len(raw))...)
			if err := os.WriteFile(path, padded, 0o600); err != nil {
				t.Fatal(err)
			}
			before := inspectionSnapshot(t, s.Root)
			report := s.Inspect(context.Background())
			if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
				t.Error("read-only corruption inspection changed state")
			}
			if extra == 0 {
				if report.Counts == nil || report.Counts.RetainedObservations != 1 || report.InvalidRecords != 0 || s.Put(context.Background(), r) != nil {
					t.Error("exact byte-boundary record refused")
				}
			} else {
				if report.Counts == nil || report.Counts.RetainedObservations != 0 || report.InvalidRecords != 1 {
					t.Error("oversized record admitted by inspection")
				}
				if err := s.Put(context.Background(), r); !errors.Is(err, ErrStoreCorrupt) {
					t.Error("oversized existing record did not quarantine/refuse")
				}
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Error("corrupt original remained published")
				}
				q, err := os.ReadDir(filepath.Join(s.Root, "quarantine"))
				if err != nil || len(q) != 1 {
					t.Error("owned corrupt bytes were not retained once")
				}
			}
		})
	}
}

func TestUsefulnessStoreRecordCapacityAndNoEviction(t *testing.T) {
	s, in := usefulnessFixture(t)
	ctx := context.Background()
	for i := 0; i < MaxUsefulnessRecords; i++ {
		row := in
		row.Rating.RatedAt = row.Rating.RatedAt.Add(time.Duration(i) * time.Second)
		if s.Put(ctx, usefulnessRequireRecord(t, row)) != nil {
			t.Fatal("healthy capacity admission failed")
		}
	}
	before := inspectionSnapshot(t, s.Root)
	over := in
	over.Rating.RatedAt = over.Rating.RatedAt.Add(time.Duration(MaxUsefulnessRecords) * time.Second)
	if err := s.Put(ctx, usefulnessRequireRecord(t, over)); !errors.Is(err, ErrStoreCapacity) {
		t.Error("over-capacity observation was admitted")
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Error("capacity refusal evicted/changed evidence")
	}
	report := s.Inspect(ctx)
	if report.Counts == nil || report.Counts.RetainedObservations != MaxUsefulnessRecords {
		t.Error("capacity inspection did not report all retained observations")
	}
}

func TestUsefulnessStoreTornPendingAndMissingInspectionStayReadOnly(t *testing.T) {
	s, in := usefulnessFixture(t)
	ctx := context.Background()
	if got := s.Inspect(ctx); got.State != "absent" || !got.Complete || got.Counts != nil {
		t.Error("absent inspector overclaimed a dataset")
	}
	if _, err := os.Lstat(s.Root); !os.IsNotExist(err) {
		t.Fatal("absent inspection created store")
	}
	r := usefulnessRequireRecord(t, in)
	if s.Put(ctx, r) != nil {
		t.Fatal("fixture put failed")
	}
	path := filepath.Join(s.Root, usefulnessFilename(r))
	if os.WriteFile(path, []byte("{\"schema_version\":"), 0o600) != nil {
		t.Fatal("torn fixture write failed")
	}
	if os.WriteFile(filepath.Join(s.Root, ".pending-private"), []byte("partial"), 0o600) != nil {
		t.Fatal("pending fixture write failed")
	}
	before := inspectionSnapshot(t, s.Root)
	report := s.Inspect(ctx)
	if report.Counts == nil || report.Counts.RetainedObservations != 0 || report.InvalidRecords != 1 || report.PendingEntries != 1 {
		t.Error("torn/pending bytes became an observation")
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Error("read-only inspector repaired corruption")
	}
	if err := os.Remove(filepath.Join(s.Root, ".lock")); err != nil {
		t.Fatal(err)
	}
	before = inspectionSnapshot(t, s.Root)
	unlocked := s.Inspect(ctx)
	if unlocked.SnapshotConsistency != "best_effort" || unlocked.Counts != nil {
		t.Error("uncoordinated snapshot exposed evaluated counts")
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Error("missing-lock read created state")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if s.Inspect(canceled).Counts != nil || s.Put(canceled, r) == nil {
		t.Error("canceled work was admitted")
	}
}
