package cliupdate

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func historyFixture(t *testing.T, state string) map[string]any {
	t.Helper()
	return map[string]any{
		"state":      state,
		"plan":       map[string]any{"name": "codex", "prior_version": "1.2.3", "target_version": "1.2.4"},
		"started_at": "2026-10-30T10:00:00Z",
		"ended_at":   "2026-10-30T10:01:00Z",
	}
}

func historyJSON(t *testing.T, record map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMaintenanceHistoryStateOppositesPreserveReceipt(t *testing.T) {
	requireMaintenancePlatform(t)
	for _, state := range []string{"refused", "deferred", "cancelled", "updated", "failed", "post_check_failed", "updating"} {
		t.Run(state, func(t *testing.T) {
			root := maintenanceTestRoot(t)
			record := historyFixture(t, state)
			if state == "updating" {
				delete(record, "ended_at")
			}
			// Additive lifecycle metadata is opaque to the review decision.
			record["process_group"], record["closure_verified"] = 123, true
			data := historyJSON(t, record)
			if err := WriteMaintenanceRecord(root, "codex", data); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "agent-codex.json")
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			got, reason, err := ReviewMaintenanceHistory(root, "codex")
			want := state == "failed" || state == "post_check_failed" || state == "updating"
			if err != nil || got != want || (want && reason != "prior_update_requires_review") || (!want && reason != "") {
				t.Fatalf("state %s: review=%t reason=%q err=%v", state, got, reason, err)
			}
			after, err := os.Lstat(path)
			if err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) {
				t.Fatal("read altered receipt identity or metadata")
			}
			remaining, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(data, remaining) {
				t.Fatal("read altered prior receipt bytes")
			}
		})
	}
}

func TestMaintenanceHistoryMissingCreatesNothing(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	if review, reason, err := ReviewMaintenanceHistory(root, "codex"); review || reason != "" || err != nil {
		t.Fatal("missing leaf is not an empty history")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal("history inspection created state")
	}
	if _, _, err := ReviewMaintenanceHistory(filepath.Join(root, "absent"), "codex"); !errors.Is(err, ErrMaintenanceRecordUnknown) {
		t.Fatal("missing root was admitted")
	}
	if _, err := os.Lstat(filepath.Join(root, "absent")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("history inspection created root")
	}
}

func TestMaintenanceHistoryMalformedSemanticOpposites(t *testing.T) {
	requireMaintenancePlatform(t)
	mutations := []struct {
		name string
		edit func(map[string]any)
	}{
		{"missing_state", func(r map[string]any) { delete(r, "state") }},
		{"unknown_state", func(r map[string]any) { r["state"] = "future_success" }},
		{"skipped_unwritten_state", func(r map[string]any) { r["state"] = "skipped" }},
		{"state_type", func(r map[string]any) { r["state"] = 1 }},
		{"missing_plan", func(r map[string]any) { delete(r, "plan") }},
		{"plan_type", func(r map[string]any) { r["plan"] = []string{"codex"} }},
		{"wrong_agent", func(r map[string]any) { r["plan"].(map[string]any)["name"] = "claude" }},
		{"noncanonical_agent", func(r map[string]any) { r["plan"].(map[string]any)["name"] = "Codex" }},
		{"missing_before", func(r map[string]any) { delete(r["plan"].(map[string]any), "prior_version") }},
		{"bad_before", func(r map[string]any) { r["plan"].(map[string]any)["prior_version"] = "1.2" }},
		{"target_type", func(r map[string]any) { r["plan"].(map[string]any)["target_version"] = 123 }},
		{"bad_target", func(r map[string]any) { r["plan"].(map[string]any)["target_version"] = "1.02.3" }},
		{"bad_prerelease", func(r map[string]any) { r["plan"].(map[string]any)["target_version"] = "1.2.3-01" }},
		{"missing_start", func(r map[string]any) { delete(r, "started_at") }},
		{"zero_start", func(r map[string]any) { r["started_at"] = "0001-01-01T00:00:00Z" }},
		{"bad_start", func(r map[string]any) { r["started_at"] = "2026-10-30" }},
		{"missing_end", func(r map[string]any) { delete(r, "ended_at") }},
		{"zero_end", func(r map[string]any) { r["ended_at"] = "0001-01-01T00:00:00Z" }},
		{"bad_end", func(r map[string]any) { r["ended_at"] = "tomorrow" }},
		{"reversed_dates", func(r map[string]any) { r["ended_at"] = "2026-10-29T10:00:00Z" }},
		{"updating_bad_end", func(r map[string]any) { r["state"], r["ended_at"] = "updating", "tomorrow" }},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			r := historyFixture(t, "updated")
			tc.edit(r)
			assertMaintenanceHistoryUnknownUnchanged(t, historyJSON(t, r))
		})
	}
	for _, data := range []string{
		`{}`, `null`, `{"state":"updated","state":"failed"}`,
		`{"state":"updated","plan":{"name":"claude","name":"codex","prior_version":"1.2.3","target_version":"1.2.4"},"started_at":"2026-10-30T10:00:00Z","ended_at":"2026-10-30T10:01:00Z"}`,
	} {
		assertMaintenanceHistoryUnknownUnchanged(t, []byte(data))
	}
}

func assertMaintenanceHistoryUnknownUnchanged(t *testing.T, data []byte) {
	t.Helper()
	root := maintenanceTestRoot(t)
	path := filepath.Join(root, "agent-codex.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if review, reason, err := ReviewMaintenanceHistory(root, "codex"); review || reason != "maintenance_history_unknown" || !errors.Is(err, ErrMaintenanceRecordUnknown) {
		t.Fatal("invalid history became admissible")
	}
	remaining, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, remaining) {
		t.Fatal("invalid history was rewritten or cleared")
	}
}

func TestMaintenanceHistoryVersionMetadataAndUpdatingZeroEnd(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	r := historyFixture(t, "updating")
	r["ended_at"] = "0001-01-01T00:00:00Z"
	r["plan"].(map[string]any)["prior_version"] = "v1.2.3-beta.1+build.8"
	if err := WriteMaintenanceRecord(root, "codex", historyJSON(t, r)); err != nil {
		t.Fatal(err)
	}
	if review, _, err := ReviewMaintenanceHistory(root, "codex"); !review || err != nil {
		t.Fatal("valid unfinished prerelease receipt not held for review")
	}
}
