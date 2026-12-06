package admiral

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
)

// A Lookout-sourced alert names the trigger id `admiral mute` accepts.
// An alert that is not from a Lookout trigger omits mute_trigger.
// steps --json emits LiveAlert; alerts --json emits AlertItem.
func TestMuteTriggerNamesLookoutTriggerAndOmitsTheRest(t *testing.T) {
	at := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	obs := []AlertObservation{
		{Kind: "account-limit", Subject: "codex/fixture", Title: "Account at its limit", Since: at},
		{Kind: "gate-blocked", Subject: "sq-fixture", Title: "Gate blocked", Project: "fixture", Lane: "worker", Since: at},
		{Kind: "policy-source", Subject: "global", Title: "Owner policy unavailable", Since: at},
		{Kind: "wake-frequency", Subject: "lookout", Title: "Admiral wake frequency elevated", Since: at},
	}
	var file AlertHoldFile
	view := ObserveAlerts(&file, obs, at)
	if len(view.Visible) != 4 || len(view.Active) != 4 {
		t.Fatalf("want four rows on both JSON surfaces, got visible %d active %d", len(view.Visible), len(view.Active))
	}
	want := map[string]string{
		"account-limit":  "T6",
		"gate-blocked":   rules.TriggerRegressedAfterPass,
		"policy-source":  "",
		"wake-frequency": "",
	}
	for _, alert := range view.Visible {
		assertMuteTrigger(t, "steps alert "+alert.Kind, alert, want[alert.Kind])
	}
	for _, item := range view.Active {
		assertMuteTrigger(t, "alerts row "+item.Condition, item, want[item.Condition])
	}
}

func assertMuteTrigger(t *testing.T, where string, row any, want string) {
	t.Helper()
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	got, present := obj["mute_trigger"]
	if want == "" {
		if present {
			t.Fatalf("%s must omit mute_trigger, got %v in %s", where, got, raw)
		}
		return
	}
	if !present || got != want {
		t.Fatalf("%s mute_trigger = %v, want %s in %s", where, got, want, raw)
	}
}
