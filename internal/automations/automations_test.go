package automations

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/triggers"
)

func TestBuildIndexPreservesAuthorityAndQuota(t *testing.T) {
	now := time.Date(2026, 9, 23, 9, 0, 0, 0, time.UTC)
	cfg := triggers.Config{Rules: []triggers.Rule{
		{Name: "brief", Schedule: "@daily", Project: "Commandem", Do: "enqueue", Task: "prepare briefing", Profile: "work"},
		{Name: "alert", Event: "failing_checks", Count: 1, Do: "notify"},
	}}
	index := BuildIndex(cfg, now, true, now.Add(time.Hour), "quota overage", nil)
	if index.SchemaVersion != 1 || len(index.Rules) != 2 || !strings.HasPrefix(index.Revision, "sha256:") {
		t.Fatalf("index = %+v", index)
	}
	brief := index.Rules[0]
	if brief.Kind != "schedule" || brief.Effect.Authority != "stage-plan-only" || !brief.Quota.Paused || brief.Profile != "work" || brief.NextEvaluation == "" || !strings.HasPrefix(brief.RetryPolicy, "none") {
		t.Fatalf("brief = %+v", brief)
	}
	if index.Rules[1].Quota.Relevant || index.Rules[1].Effect.Authority != "local-notification" {
		t.Fatalf("alert = %+v", index.Rules[1])
	}
}

func TestHistoryRoundTripIsExactRevisionAndPrivate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := triggers.Rule{Name: "brief", Schedule: "@daily", Do: "enqueue", Task: "brief", Owner: "ops", Profile: "work"}
	now := time.Date(2026, 9, 23, 9, 0, 0, 0, time.UTC)
	e := NewHistory(r, "sha256:config", "Commandem", "succeeded", "manual run-now", "run-1", "", now)
	if err := AppendHistory(e); err != nil {
		t.Fatal(err)
	}
	got, err := LoadHistory(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Revision != RuleRevision(r) || got[0].ConfigRevision != "sha256:config" || got[0].Replay != "commandem://replay/run-1" || got[0].Permission != "queue.plan" {
		t.Fatalf("history = %+v", got)
	}
}
