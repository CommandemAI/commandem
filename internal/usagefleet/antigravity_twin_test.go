package usagefleet

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

const twinTable = "Gemini Models\tWeekly Limit Remaining\t0%\t2026-12-13T06:55:20Z\n" +
	"Claude and GPT models\tWeekly Limit Remaining\t50%\t2026-12-13T12:39:25Z\n"

func TestAntigravityTwinAccountsAreNamed(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	accts := []AntigravityAccount{
		{Name: "default", Quota: agents.ParseAntigravityUsage(twinTable, now)},
		{Name: "example-account", Quota: agents.ParseAntigravityUsage(twinTable, now)},
		{Name: "distinct", Quota: agents.ParseAntigravityUsage(strings.Replace(twinTable, "50%", "60%", 1), now)},
		{Name: "none"},
	}
	MarkSameQuota(accts)
	rows := AntigravityRows(accts[1], now)
	if len(rows) == 0 || !strings.Contains(rows[0].Source, "same quota as default; likely one sign-in") ||
		len(rows[0].SameQuotaAs) != 1 || rows[0].SameQuotaAs[0] != "default" {
		t.Fatalf("twin row = %+v", rows)
	}
	for _, i := range []int{2, 3} {
		if len(accts[i].SameQuotaAs) != 0 {
			t.Fatalf("%s must not be a twin: %v", accts[i].Name, accts[i].SameQuotaAs)
		}
	}
}
