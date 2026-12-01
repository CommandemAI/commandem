package usagefleet

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const describeBudgetsFixture = `{"Budgets":[
{"BudgetName":"other-team","BudgetLimit":{"Amount":"5.0","Unit":"USD"},"CalculatedSpend":{"ActualSpend":{"Amount":"1.0","Unit":"USD"}}},
{"BudgetName":"commandem-monthly-gross","BudgetType":"COST","TimeUnit":"MONTHLY",
 "BudgetLimit":{"Amount":"100.0","Unit":"USD"},
 "CalculatedSpend":{"ActualSpend":{"Amount":"42.5","Unit":"USD"},"ForecastedSpend":{"Amount":"88.25","Unit":"USD"}}}]}`

// fakeAWS installs an aws script on PATH that logs each call, then runs body.
func fakeAWS(t *testing.T, body string) (callLog string) {
	t.Helper()
	dir := t.TempDir()
	callLog = filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$@\" >> '" + callLog + "'\n" + body
	if err := os.WriteFile(filepath.Join(dir, "aws"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	return callLog
}

func calls(t *testing.T, log string) int {
	b, err := os.ReadFile(log)
	if err != nil {
		return 0
	}
	return strings.Count(string(b), "\n")
}

var okScript = "case \"$1\" in\nsts) echo 000000000000;;\nbudgets) cat <<'ENDJSON'\n" + describeBudgetsFixture + "\nENDJSON\n;;\nesac\n"

func TestAWSBudgetParsesDescribeBudgets(t *testing.T) {
	fakeAWS(t, okScript)
	now := time.Now()
	r := AWSBudgetMode(context.Background(), now, false)
	if len(r.Budgets) != 1 {
		t.Fatalf("want only the commandem budget: %+v", r)
	}
	b := r.Budgets[0]
	if b.Actual != 42.5 || b.Limit != 100 || b.Forecast == nil || *b.Forecast != 88.25 {
		t.Fatalf("figures: %+v", b)
	}
	row := AWSBudgetRows(r, now.Add(120*time.Second))[0]
	if row.Provider != "aws" || *row.AmountUSD != 42.5 || *row.UsedPct != 42.5 || *row.Freshness != 120 ||
		!strings.Contains(row.Source, "forecast $88.25") || !strings.Contains(row.Source, "$100.00 limit") {
		t.Fatalf("row: %+v", row)
	}
}

func TestAWSBudgetCacheTTL(t *testing.T) {
	log := fakeAWS(t, okScript)
	now := time.Now()
	AWSBudgetMode(context.Background(), now, false)
	first := calls(t, log)
	AWSBudgetMode(context.Background(), now.Add(30*time.Minute), false)
	if calls(t, log) != first {
		t.Fatal("fresh cache must not call aws")
	}
	AWSBudgetMode(context.Background(), now.Add(61*time.Minute), false)
	if calls(t, log) == first {
		t.Fatal("expired cache must refetch")
	}
}

func TestAWSBudgetFailureIsUnavailableNotZero(t *testing.T) {
	fakeAWS(t, "echo 'Unable to locate credentials a@b.com' >&2\nexit 255\n")
	now := time.Now()
	rows := AWSBudgetRows(AWSBudgetMode(context.Background(), now, false), now)
	if len(rows) != 1 || rows[0].Evidence != EvidenceUnavailable || rows[0].AmountUSD != nil || rows[0].UsedPct != nil {
		t.Fatalf("row: %+v", rows)
	}
	if strings.Contains(rows[0].Source, "a@b.com") || !strings.Contains(rows[0].Source, "unavailable") {
		t.Fatalf("source: %q", rows[0].Source)
	}
}

func TestAWSBudgetCachedReadNeverExecsAWS(t *testing.T) {
	log := fakeAWS(t, okScript)
	r := AWSBudgetMode(context.Background(), time.Now(), true)
	if calls(t, log) != 0 {
		t.Fatal("--cached ran aws")
	}
	if r.Unavailable == "" || len(r.Budgets) != 0 {
		t.Fatalf("empty cache must be unavailable: %+v", r)
	}
	AWSBudgetMode(context.Background(), time.Now(), false)
	before := calls(t, log)
	r = AWSBudgetMode(context.Background(), time.Now(), true)
	if calls(t, log) != before || len(r.Budgets) != 1 {
		t.Fatalf("cached read: %+v", r)
	}
}

func TestAWSBudgetRowAdditiveToFold(t *testing.T) {
	now := time.Now()
	base := Fold(Inputs{Now: now, AWSConfigured: true})
	r := AWSBudgetReading{FetchedAt: now, Unavailable: "x"}
	with := Fold(Inputs{Now: now, AWSConfigured: true, AWSBudget: &r})
	if len(with) != len(base)+1 || with[len(base)-1].Provider != "aws bedrock" {
		t.Fatalf("legacy row must stay: %d vs %d", len(with), len(base))
	}
}
