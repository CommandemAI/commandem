package announce

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDeliveryReaderAcceptsTheNativeWriterLock(t *testing.T) {
	for _, withLock := range []bool{false, true} {
		name := "without_native_lock"
		if withLock {
			name = "with_native_lock"
		}
		t.Run(name, func(t *testing.T) {
			dir := namedFixture(t)
			if info, err := os.Stat(dir); err != nil || !namedDirectorySafe(info) {
				t.Fatal("INSTRUMENT_INVALID: healthy private directory not admitted")
			}
			now := time.Unix(1000, 0).UTC()
			receipt := testReceipt("native-writer-control", now)
			receipt.To = "codex@11111111-1111-4111-8111-111111111111"
			trace := deliveryTrace{SchemaVersion: 1, ID: receipt.ID, SelectedAt: now,
				ConfirmationDeadline: now.Add(30 * time.Second), Receivers: []deliveryReceiver{{
					Lane: "codex@11111111-1111-4111-8111-111111111111", Acknowledgement: "unknown",
					Stages: []DeliveryStage{{Stage: "lane_selected", At: now}},
				}}}
			body, err := json.Marshal(trace)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, receipt.ID+".json"), body, 0600); err != nil {
				t.Fatal(err)
			}
			if withLock {
				if err := os.WriteFile(filepath.Join(dir, ".delivery.lck"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			rows, source := ReadDeliveryStatuses(dir, []Receipt{receipt}, now)
			if source != "available" || len(rows) != 1 {
				t.Fatalf("native writer layout must remain readable: source=%q rows=%d", source, len(rows))
			}
		})
	}
}

func TestDeliveryReaderRefusesUnsafeNativeLocks(t *testing.T) {
	for _, kind := range []string{"nonempty", "symlink", "multiple_links", "public_mode"} {
		t.Run(kind, func(t *testing.T) {
			dir := namedFixture(t)
			lock := filepath.Join(dir, ".delivery.lck")
			switch kind {
			case "nonempty":
				if err := os.WriteFile(lock, []byte("not a lock"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				target := filepath.Join(t.TempDir(), "unrelated")
				if err := os.WriteFile(target, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, lock); err != nil {
					t.Fatal(err)
				}
			case "multiple_links":
				target := filepath.Join(t.TempDir(), "unrelated")
				if err := os.WriteFile(target, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(target, lock); err != nil {
					t.Fatal(err)
				}
			case "public_mode":
				if err := os.WriteFile(lock, nil, 0644); err != nil {
					t.Fatal(err)
				}
			}
			_, source := ReadDeliveryStatuses(dir, []Receipt{testReceipt("unsafe-lock", time.Unix(1000, 0).UTC())}, time.Unix(1000, 0).UTC())
			if source != "unsafe" && source != "invalid" {
				t.Fatalf("unsafe native lock admitted: source=%q", source)
			}
		})
	}
}

func TestDeliveryReaderNamesTraceCapacityWithoutClaimingAcceptance(t *testing.T) {
	for _, count := range []int{1, deliveryMaxFiles} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			dir := namedFixture(t)
			now := time.Unix(1000, 0).UTC()
			for n := 0; n < count; n++ {
				id := fmt.Sprintf("prior-%03d", n)
				trace := deliveryTrace{SchemaVersion: 1, ID: id, SelectedAt: now, ConfirmationDeadline: now.Add(30 * time.Second), Receivers: []deliveryReceiver{{Lane: "codex@11111111-1111-4111-8111-111111111111", Acknowledgement: "unknown", Stages: []DeliveryStage{{Stage: "lane_selected", At: now}}}}}
				body, err := json.Marshal(trace)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, id+".json"), body, 0600); err != nil {
					t.Fatal(err)
				}
			}
			rows, source := ReadDeliveryStatuses(dir, []Receipt{testReceipt("not-observed", now)}, now)
			if source != "available" || len(rows) != 1 {
				t.Fatalf("invalid capacity control: %q %d", source, len(rows))
			}
			if count < deliveryMaxFiles {
				if rows[0].SourceStatus != "missing" || rows[0].Status == "provider_acknowledged" {
					t.Fatalf("missing trace must stay unknown: %+v", rows[0])
				}
				return
			}
			want := "observation_capacity"
			if rows[0].Status != want {
				t.Fatalf("got %q want %q", rows[0].Status, want)
			}
		})
	}
}
