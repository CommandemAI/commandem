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

// Native records use snake_case JSON keys. A Go-marshal/Go-unmarshal loop
// alone cannot detect a malformed Go tag shared by both halves of that loop.
func TestDeliveryReaderAcceptsNativeSnakeCaseDeadline(t *testing.T) {
	dir := namedFixture(t)
	body := []byte(`{"schema_version":1,"id":"native-snake","selected_at":"1970-01-01T00:16:40Z","confirmation_deadline":"1970-01-01T00:17:10Z","overflow_count":0,"receivers":[{"lane":"codex@11111111-1111-4111-8111-111111111111","bubble_id":"22222222-2222-4222-8222-222222222222","generation":7,"acknowledgement":"codex_steer","stages":[{"stage":"lane_selected","at":"1970-01-01T00:16:40Z"},{"stage":"write_started","at":"1970-01-01T00:16:41Z"},{"stage":"bytes_written","at":"1970-01-01T00:16:42Z"},{"stage":"retired","at":"1970-01-01T00:17:10Z","reason":"confirmation_deadline"}]}]}`)
	if err := os.WriteFile(filepath.Join(dir, "native-snake.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	rows, source := ReadDeliveryStatuses(dir, []Receipt{testReceipt("native-snake", time.Unix(1000, 0).UTC())}, time.Unix(1031, 0).UTC())
	if source != "available" || len(rows) != 1 || rows[0].Status != "not_confirmed" {
		t.Fatalf("native snake_case trace rejected or misclassified: source=%q rows=%+v", source, rows)
	}
}
