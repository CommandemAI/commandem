package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const agyScarcruxErr = "antigravity: exit status 3: Antigravity ended with ERROR: Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 161h6m21s."

func agyLimitsEnv(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
}

func TestRecordAntigravityLimitParsesResetsIn(t *testing.T) {
	agyLimitsEnv(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	if !RecordAntigravityLimit("example-account", agyScarcruxErr, now) {
		t.Fatal("quota error was not recorded")
	}
	got := AntigravityLimits()["example-account"]
	want := now.Add(161*time.Hour + 6*time.Minute + 21*time.Second).Format(time.RFC3339)
	if got.ResetsAt != want {
		t.Fatalf("resets_at = %q, want %q", got.ResetsAt, want)
	}
	if strings.Contains(got.Source, "exit status") || !strings.HasPrefix(got.Source, "Individual quota reached") {
		t.Fatalf("source should be the provider limit line: %q", got.Source)
	}
}

func TestRecordAntigravityLimitReplacesAndIgnoresOtherErrors(t *testing.T) {
	agyLimitsEnv(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	if RecordAntigravityLimit("a", "Antigravity ended with ERROR: network unreachable", now) {
		t.Fatal("a non-quota error must not be recorded")
	}
	RecordAntigravityLimit("a", agyScarcruxErr, now)
	RecordAntigravityLimit("b", agyScarcruxErr, now)
	RecordAntigravityLimit("a", "usage limit reached, Resets in 1h", now.Add(time.Minute))
	l := AntigravityLimits()
	if len(l) != 2 || l["a"].ResetsAt != now.Add(time.Minute+time.Hour).Format(time.RFC3339) {
		t.Fatalf("one entry per account, latest wins: %+v", l)
	}
}

func TestRecordAntigravityLimitAbsoluteAndUnknown(t *testing.T) {
	agyLimitsEnv(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.Local)
	RecordAntigravityLimit("", "usage limit reached. Available after Nov 21 at 9:54 PM", now)
	RecordAntigravityLimit("x", "Individual quota reached.", now)
	l := AntigravityLimits()
	want := time.Date(2026, 11, 21, 21, 54, 0, 0, time.Local).UTC().Format(time.RFC3339)
	if l["default"].ResetsAt != want {
		t.Fatalf("absolute reset = %q, want %q", l["default"].ResetsAt, want)
	}
	if l["x"].ResetsAt != "unknown" {
		t.Fatalf("no reset text must record unknown: %+v", l["x"])
	}
}

func TestRecordAntigravityLimitNewerSchemaAndCorrupt(t *testing.T) {
	agyLimitsEnv(t)
	now := time.Now()
	p := filepath.Join(os.Getenv("COMMANDEM_SUPPORT_DIR"), "antigravity_limits.json")
	_ = os.WriteFile(p, []byte(`{"schema":9,"limits":[]}`), 0o600)
	if RecordAntigravityLimit("a", agyScarcruxErr, now) {
		t.Fatal("must not rewrite a newer-schema file")
	}
	_ = os.WriteFile(p, []byte(`{not json`), 0o600)
	if !RecordAntigravityLimit("a", agyScarcruxErr, now) {
		t.Fatal("corrupt file should be quarantined and rewritten")
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Fatal("corrupt file not quarantined")
	}
}
