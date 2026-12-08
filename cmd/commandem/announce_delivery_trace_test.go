//go:build darwin || linux

package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
)

func TestAnnounceHistoryTraceIsAdditiveAndNeverTurnsBytesIntoAcceptance(t *testing.T) {
	for _, kind := range []string{"byte_only_deadline", "unsupported", "ack", "routed"} {
		t.Run(kind, func(t *testing.T) {
			f := namedBaselineFixture(t)
			now := time.Now().UTC().Add(-time.Minute)
			receipt := announce.Receipt{ID: "trace-cli", Project: namedBaselineProject, Outcome: announce.OutcomeDelivered,
				StagedAt: now, ResolvedAt: now.Add(time.Second), To: namedBaselineAddressA, From: "claude", MatchingLanes: 1, Reason: announce.ReasonLiveLaneAccepted}
			if err := announce.WriteReceipt(receipt); err != nil {
				t.Fatal(err)
			}
			event := func(stage string, at time.Time, reason string) map[string]any {
				e := map[string]any{"stage": stage, "at": at.Format(time.RFC3339Nano)}
				if reason != "" {
					e["reason"] = reason
				}
				return e
			}
			stages := []map[string]any{event("lane_selected", now, "")}
			ack := "codex_steer"
			want := "not_confirmed"
			label := "not confirmed"
			if kind == "routed" {
				ack = "unknown"
				want = "routing_unobserved"
				label = "observation unavailable after routing"
				stages = append(stages, event("retired", now.Add(time.Second), "routing_unobserved"))
			} else {
				stages = append(stages, event("write_started", now.Add(time.Second), ""), event("bytes_written", now.Add(2*time.Second), ""))
				if kind == "ack" {
					want = "provider_acknowledged"
					label = "accepted by agent"
					stages = append(stages, event("provider_acknowledged", now.Add(3*time.Second), ""))
				} else {
					stages = append(stages, event("retired", now.Add(30*time.Second), "confirmation_deadline"))
				}
				if kind == "unsupported" {
					ack = "unavailable"
					want = "delivered"
					label = "delivered"
				}
			}
			trace := map[string]any{"schema_version": 1, "id": receipt.ID, "selected_at": now.Format(time.RFC3339Nano), "confirmation_deadline": now.Add(30 * time.Second).Format(time.RFC3339Nano), "overflow_count": 0,
				"receivers": []map[string]any{{"lane": namedBaselineAddressA, "bubble_id": "22222222-2222-4222-8222-222222222222", "generation": 7, "acknowledgement": ack, "stages": stages}}}
			raw, err := json.Marshal(trace)
			if err != nil {
				t.Fatal(err)
			}
			chatLanesWrite(t, filepath.Join(f.support, "announce_delivery", receipt.ID+".json"), raw)
			before := chatLanesTree(t, f.home)
			defer chatLanesTreeUnchanged(t, f.home, before)
			result := namedCLIRequireSuccess(t, false, "announce", "--history", "--json")
			var output map[string]json.RawMessage
			if err := json.Unmarshal([]byte(result.stdout), &output); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"schema_version", "receipts", "deferred", "waiting_tabs", "open_tabs_source_status", "open_tabs_warnings", "delivery_statuses", "delivery_source_status"} {
				if _, ok := output[key]; !ok {
					t.Fatalf("missing additive/legacy key %s", key)
				}
			}
			var rows []announce.Receipt
			if err := json.Unmarshal(output["receipts"], &rows); err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].Outcome != announce.OutcomeDelivered || rows[0].Reason != announce.ReasonLiveLaneAccepted {
				t.Fatalf("frozen routing outcome rewritten: %s", result.stdout)
			}
			var statuses []announce.DeliveryStatus
			if err := json.Unmarshal(output["delivery_statuses"], &statuses); err != nil {
				t.Fatal(err)
			}
			if len(statuses) != 1 || statuses[0].Status != want {
				t.Fatalf("wrong actual CLI projection: %s", result.stdout)
			}
			prose := chatLanesRun(t, false, "announce", "--history")
			if prose.code != 0 || prose.stderr != "" || prose.commandError != "" {
				t.Fatalf("history text failed: %+v", prose)
			}
			text := prose.stdout
			if !strings.Contains(text, label) || !strings.Contains(text, "last stage:") {
				t.Fatalf("named state or exact stage missing: %s", text)
			}
			if kind == "routed" && !strings.Contains(text, "session routing continued without a write observer") {
				t.Fatalf("routing handoff explanation missing: %s", text)
			}
			if kind != "ack" && strings.Contains(text, "accepted by agent") {
				t.Fatalf("byte/routing evidence became acceptance: %s", text)
			}
			if strings.Contains(result.stdout, `"message"`) || strings.Contains(result.stdout, `"options"`) {
				t.Fatal("trace history included note content")
			}
		})
	}
}
