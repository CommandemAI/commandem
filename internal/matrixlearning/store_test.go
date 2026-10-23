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

func validStoreFixture(t *testing.T) (Store, Event, Event, Event) {
	t.Helper()
	if !storeSupported() {
		t.Skip("descriptor-safe store is qualified on Darwin/Linux only")
	}
	op := validOpportunityFixture()
	prepared, err := NewPreparedEvent(op)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := op.Digest()
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{op.Candidates[0].CandidateHash, op.Candidates[1].CandidateHash}
	reviewed, err := NewReviewEvent(Review{OpportunityID: op.ID, PreparedDigest: digest, ReviewHash: digestFixture("sealed-review"), PayloadHash: digestFixture("payload"), SelectedCandidateIDs: ids})
	if err != nil {
		t.Fatal(err)
	}
	delivered, err := NewDeliveryEvent(Delivery{OpportunityID: op.ID, PreparedDigest: digest, ReviewID: reviewed.ID, ManifestHash: digestFixture("manifest"), DestinationRouteHash: op.DestinationRouteHash, DestinationHash: digestFixture("actual-new-session"), PayloadHash: reviewed.Review.PayloadHash, DeliveredCandidateIDs: ids, WrittenAt: op.PreparedAt.Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	return Store{Root: filepath.Join(t.TempDir(), "matrix_learning_v1")}, prepared, reviewed, delivered
}
func storeRecordNames(t *testing.T, root string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(root, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return matches
}
func TestStoreCapturesThreeStagesAndIdempotentRetries(t *testing.T) {
	s, p, r, d := validStoreFixture(t)
	ctx := context.Background()
	for _, e := range []Event{p, r, d, p, r, d} {
		if err := s.Put(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if len(storeRecordNames(t, s.Root)) != 3 {
		t.Fatal("retry duplicated immutable records")
	}
	got, err := s.ReadPrepared(ctx, p.OpportunityID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, *p.Prepared) {
		t.Fatal("prepared evidence changed")
	}
	info, err := os.Lstat(s.Root)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("root permissions: %v %v", info, err)
	}
	for _, name := range storeRecordNames(t, s.Root) {
		info, err := os.Lstat(name)
		if err != nil || info.Mode().Perm() != 0o600 || !info.Mode().IsRegular() {
			t.Fatalf("record permissions: %v %v", info, err)
		}
	}
	names, err := os.ReadDir(s.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if len(n.Name()) > 9 && n.Name()[:9] == ".pending-" {
			t.Fatal("owned publication temporary remains")
		}
	}
}
func TestStoreSameAnchorFeatureConflictNeverOverwrites(t *testing.T) {
	s, p, _, _ := validStoreFixture(t)
	ctx := context.Background()
	if err := s.Put(ctx, p); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Root, eventFilename(p))
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	op := *p.Prepared
	op.Candidates = append([]CandidateSnapshot(nil), op.Candidates...)
	v := true
	op.Candidates[1].Features.SharedFile = &v
	changed, err := NewPreparedEvent(op)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, changed); !errors.Is(err, ErrStoreConflict) {
		t.Fatalf("changed evidence err=%v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("conflict overwrote retained evidence")
	}
}
func TestStoreRequiresExactPreparedAndReviewedLinks(t *testing.T) {
	for _, name := range []string{"review_without_prepared", "delivery_without_review", "review_digest", "review_excluded", "delivery_payload", "delivery_route", "delivery_set", "delivery_time", "delivery_wrong_review"} {
		t.Run(name, func(t *testing.T) {
			s, p, r, d := validStoreFixture(t)
			ctx := context.Background()
			if name == "review_without_prepared" {
				if err := s.Put(ctx, r); err == nil {
					t.Fatal("review without anchor accepted")
				}
				return
			}
			if name == "review_excluded" {
				p.Prepared.Candidates[1].State = CandidateExcluded
				p.Prepared.Candidates[1].Exclusion = ExclusionPrivacyBlocked
				var err error
				p, err = NewPreparedEvent(*p.Prepared)
				if err != nil {
					t.Fatal(err)
				}
				digest, err := p.Prepared.Digest()
				if err != nil {
					t.Fatal(err)
				}
				r.Review.PreparedDigest = digest
				r, err = NewReviewEvent(*r.Review)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Put(ctx, p); err != nil {
				t.Fatal(err)
			}
			if name == "delivery_without_review" {
				if err := s.Put(ctx, d); err == nil {
					t.Fatal("delivery without review accepted")
				}
				return
			}
			if name == "review_digest" {
				r.Review.PreparedDigest = digestFixture("different-prepared")
				var err error
				r, err = NewReviewEvent(*r.Review)
				if err != nil {
					t.Fatal(err)
				}
			}
			if name == "review_digest" || name == "review_excluded" {
				if err := s.Put(ctx, r); !errors.Is(err, ErrStoreConflict) {
					t.Fatalf("bad review accepted: %v", err)
				}
				return
			}
			if err := s.Put(ctx, r); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "delivery_payload":
				d.Delivery.PayloadHash = digestFixture("other-payload")
			case "delivery_route":
				d.Delivery.DestinationRouteHash = digestFixture("other-route")
			case "delivery_set":
				d.Delivery.DeliveredCandidateIDs = d.Delivery.DeliveredCandidateIDs[:1]
			case "delivery_time":
				d.Delivery.WrittenAt = p.Prepared.PreparedAt.Add(-time.Second)
			case "delivery_wrong_review":
				d.Delivery.ReviewID = digestFixture("absent-review")
			}
			var err error
			d, err = NewDeliveryEvent(*d.Delivery)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Put(ctx, d); err == nil {
				t.Fatal("mismatched delivery accepted")
			}
			if len(storeRecordNames(t, s.Root)) != 2 {
				t.Fatal("failed delivery published an event")
			}
		})
	}
}
func TestStoreCancelledCaptureDoesNotCreateState(t *testing.T) {
	s, p, _, _ := validStoreFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Put(ctx, p); !errors.Is(err, context.Canceled) {
		t.Fatalf("Put cancelled: %v", err)
	}
	if _, err := os.Lstat(s.Root); !os.IsNotExist(err) {
		t.Fatal("cancelled Put created store")
	}
	if _, err := s.ReadPrepared(ctx, p.OpportunityID); !errors.Is(err, context.Canceled) {
		t.Fatalf("Read cancelled: %v", err)
	}
	if _, err := os.Lstat(s.Root); !os.IsNotExist(err) {
		t.Fatal("cancelled read created store")
	}
}
func TestStoreCorruptRecordsQuarantineExactBytes(t *testing.T) {
	for _, name := range []string{"truncated", "second_json", "unknown_field", "wrong_digest", "future_schema", "oversize", "empty"} {
		t.Run(name, func(t *testing.T) {
			s, p, _, _ := validStoreFixture(t)
			ctx := context.Background()
			if err := s.Put(ctx, p); err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			switch name {
			case "truncated":
				body = body[:len(body)/2]
			case "second_json":
				body = append(body, []byte(" {}")...)
			case "unknown_field":
				var raw map[string]any
				if err := json.Unmarshal(body, &raw); err != nil {
					t.Fatal(err)
				}
				raw["unknown_private_canary"] = "ignored"
				body, err = json.Marshal(raw)
				if err != nil {
					t.Fatal(err)
				}
			case "wrong_digest":
				p.ID = digestFixture("forged-id")
				body, err = json.Marshal(p)
				if err != nil {
					t.Fatal(err)
				}
			case "future_schema":
				p.SchemaVersion++
				body, err = json.Marshal(p)
				if err != nil {
					t.Fatal(err)
				}
			case "oversize":
				body = bytes.Repeat([]byte("x"), MaxRecordBytes+1)
			case "empty":
				body = nil
			}
			path := filepath.Join(s.Root, eventFilename(p))
			if err := os.WriteFile(path, body, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ReadPrepared(ctx, p.OpportunityID); !errors.Is(err, ErrStoreCorrupt) {
				t.Fatalf("corrupt read: %v", err)
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatal("corrupt active record remains")
			}
			q, err := filepath.Glob(filepath.Join(s.Root, "quarantine", "*.json"))
			if err != nil || len(q) != 1 {
				t.Fatalf("quarantine=%v err=%v", q, err)
			}
			after, err := os.ReadFile(q[0])
			if err != nil || !bytes.Equal(after, body) {
				t.Fatal("quarantine did not retain exact admitted bytes")
			}
		})
	}
}
func TestStoreExactByteBoundaryAndNoPrefixAcceptance(t *testing.T) {
	s, p, _, _ := validStoreFixture(t)
	ctx := context.Background()
	if err := s.Put(ctx, p); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	body = append(body, bytes.Repeat([]byte(" "), MaxRecordBytes-len(body))...)
	path := filepath.Join(s.Root, eventFilename(p))
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadPrepared(ctx, p.OpportunityID); err != nil {
		t.Fatalf("exact byte ceiling: %v", err)
	}
	body = append(body, ' ')
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadPrepared(ctx, p.OpportunityID); !errors.Is(err, ErrStoreCorrupt) {
		t.Fatalf("valid-prefix oversized record admitted: %v", err)
	}
}
func TestStoreCapacityRefusesWithoutEvictionAndRetryStillWorks(t *testing.T) {
	s, p, r, _ := validStoreFixture(t)
	ctx := context.Background()
	if err := s.Put(ctx, p); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < MaxStoreRecords; i++ {
		if err := os.WriteFile(filepath.Join(s.Root, fmt.Sprintf("reserved-%04d.json", i)), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Put(ctx, p); err != nil {
		t.Fatalf("identical retry at cap: %v", err)
	}
	if err := s.Put(ctx, r); !errors.Is(err, ErrStoreCapacity) {
		t.Fatalf("cap did not refuse: %v", err)
	}
	if len(storeRecordNames(t, s.Root)) != MaxStoreRecords {
		t.Fatal("capacity refusal evicted evidence")
	}
}
func TestStoreFullQuarantineRefusesWithoutLosingCorruptRecord(t *testing.T) {
	s, p, _, _ := validStoreFixture(t)
	ctx := context.Background()
	if err := s.Put(ctx, p); err != nil {
		t.Fatal(err)
	}
	q := filepath.Join(s.Root, "quarantine")
	if err := os.Mkdir(q, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxQuarantineRecords; i++ {
		if err := os.WriteFile(filepath.Join(q, fmt.Sprintf("reserved-%04d.json", i)), []byte("retained"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(s.Root, eventFilename(p))
	if err := os.WriteFile(path, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadPrepared(ctx, p.OpportunityID); !errors.Is(err, ErrStoreCapacity) {
		t.Fatalf("full quarantine: %v", err)
	}
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "partial" {
		t.Fatal("full quarantine lost corrupt record")
	}
}
func TestStoreUnsupportedPlatformRefusesBeforeMutation(t *testing.T) {
	if storeSupported() {
		t.Skip("unsupported-platform branch only")
	}
	op := validOpportunityFixture()
	e, err := NewPreparedEvent(op)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "matrix_learning_v1")
	s := Store{Root: root}
	if err := s.Put(context.Background(), e); !errors.Is(err, ErrStoreUnsupported) {
		t.Fatalf("unsupported Put: %v", err)
	}
	if _, err := s.ReadPrepared(context.Background(), op.ID); !errors.Is(err, ErrStoreUnsupported) {
		t.Fatalf("unsupported read: %v", err)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatal("unsupported store mutated disk")
	}
}

func TestStoreReadMissingNeverCreatesState(t *testing.T) {
	s, p, _, _ := validStoreFixture(t)
	if _, err := s.ReadPrepared(context.Background(), p.OpportunityID); !errors.Is(err, ErrPreparedMissing) {
		t.Fatalf("missing read: %v", err)
	}
	if _, err := os.Lstat(s.Root); !os.IsNotExist(err) {
		t.Fatal("missing read created state")
	}
	if _, err := s.ReadPrepared(context.Background(), "../private-canary"); !errors.Is(err, ErrStoreRefused) {
		t.Fatalf("unsafe id: %v", err)
	}
}
func TestStoreStartCleanReviewNeverBecomesDelivered(t *testing.T) {
	s, p, r, d := validStoreFixture(t)
	ctx := context.Background()
	if err := s.Put(ctx, p); err != nil {
		t.Fatal(err)
	}
	r.Review.StartClean = true
	r.Review.SelectedCandidateIDs = nil
	r.Review.PayloadHash = ""
	var err error
	r, err = NewReviewEvent(*r.Review)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, r); err != nil {
		t.Fatal(err)
	}
	d.Delivery.ReviewID = r.ID
	d, err = NewDeliveryEvent(*d.Delivery)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, d); !errors.Is(err, ErrStoreConflict) {
		t.Fatalf("clean start acquired delivery: %v", err)
	}
}
func TestStoreLaterPartialCorruptionRefusesReviewAndQuarantines(t *testing.T) {
	s, p, r, _ := validStoreFixture(t)
	ctx := context.Background()
	if err := s.Put(ctx, p); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Root, eventFilename(p))
	if err := os.WriteFile(path, []byte(`{"schema_version":1`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, r); !errors.Is(err, ErrStoreCorrupt) {
		t.Fatalf("partial anchor used for review: %v", err)
	}
	if len(storeRecordNames(t, s.Root)) != 0 {
		t.Fatal("later corruption left a published stage")
	}
	q, err := filepath.Glob(filepath.Join(s.Root, "quarantine", "*.json"))
	if err != nil || len(q) != 1 {
		t.Fatalf("quarantine missing: %v %v", q, err)
	}
}
