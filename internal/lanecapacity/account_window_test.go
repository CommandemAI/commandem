package lanecapacity

import (
	"encoding/json"
	"testing"
	"time"
)

func TestFiveHourNearLimitBlocksEvenWithWeeklyRoom(t *testing.T) {
	now := time.Date(2026, 11, 29, 22, 0, 0, 0, time.UTC)
	var account Account
	if err := json.Unmarshal([]byte(`{"provider":"codex","account":"fixture","weekly_used_pct":50,"as_of":"2026-11-29T22:00:00Z","five_hour_used_pct":92,"five_hour_as_of":"2026-11-29T22:00:00Z","five_hour_resets_at":"2026-11-30T01:00:00Z"}`), &account); err != nil {
		t.Fatal(err)
	}
	load := 0.5
	disk := uint64(80 << 30)
	report := Derive(Report{BuildSlots: 2, LoadPerCore: &load, FreeDiskBytes: &disk, Workbenches: []Pool{{Provider: "codex"}}, Accounts: []Account{account}}, now)
	if report.Accounts[0].Verdict != "busy" {
		t.Fatalf("92 percent of5h must block despite weekly room: %+v", report.Accounts[0])
	}
}

func TestKnownWeeklyNotApplicableStillUsesFiveHourEvidence(t *testing.T) {
	now := time.Date(2026, 11, 29, 22, 0, 0, 0, time.UTC)
	var account Account
	if err := json.Unmarshal([]byte(`{"provider":"claude","account":"fixture","weekly_evidence":"not_applicable","five_hour_used_pct":20,"five_hour_as_of":"2026-11-29T22:00:00Z","five_hour_resets_at":"2026-11-30T01:00:00Z"}`), &account); err != nil {
		t.Fatal(err)
	}
	load := 0.5
	disk := uint64(80 << 30)
	report := Derive(Report{BuildSlots: 2, LoadPerCore: &load, FreeDiskBytes: &disk, Workbenches: []Pool{{Provider: "claude"}}, Accounts: []Account{account}}, now)
	if report.Accounts[0].Verdict != "available" {
		t.Fatalf("known absent weekly quota is not an unknown window: %+v", report.Accounts[0])
	}
}

func TestUnknownOrStaleFiveHourEvidenceNeverConfirmsRoom(t *testing.T) {
	now := time.Now().UTC()
	for _, change := range []func(*Account){
		func(a *Account) { a.FiveHourUsedPct = nil },
		func(a *Account) { a.FiveHourAsOf = now.Add(-time.Hour).Format(time.RFC3339) },
		func(a *Account) { a.FiveHourAsOf = now.Add(time.Minute).Format(time.RFC3339) },
		func(a *Account) { a.FiveHourResetsAt = now.Add(-time.Second).Format(time.RFC3339) },
		func(a *Account) { a.FiveHourResetsAt = "" },
	} {
		weekly, short := 20., 20.
		load := 0.1
		disk := uint64(80 << 30)
		account := Account{Provider: "codex", Account: "fixture", UsedPct: &weekly, AsOf: now.Format(time.RFC3339), FiveHourUsedPct: &short, FiveHourAsOf: now.Format(time.RFC3339), FiveHourResetsAt: now.Add(time.Hour).Format(time.RFC3339)}
		change(&account)
		got := Derive(Report{BuildSlots: 2, LoadPerCore: &load, FreeDiskBytes: &disk, Workbenches: []Pool{{Provider: "codex"}}, Accounts: []Account{account}}, now)
		if got.Accounts[0].Verdict != "unknown" {
			t.Fatalf("unqualified five-hour evidence confirmed headroom: %+v", got.Accounts[0])
		}
	}
}
