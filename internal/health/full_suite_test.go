package health

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckFullSuiteSurfacesRedStaleAndGreen(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "scripts", "git-hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scripts", "git-hooks", "background-suite.sh"), []byte("#"), 0o755); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(t.TempDir(), "l.json")
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	if got := checkFullSuiteAt(dir, ledger, now); got.Status != StatusFail {
		t.Errorf("configured suite without a run must fail: %+v", got)
	}
	green := `"last_green":{"at":"2026-12-10T10:00:00Z"}`
	for _, tc := range []struct {
		name, body string
		want       Status
	}{
		{"fresh green", `{"schema":1,` + green + `}`, StatusPass},
		{"red nightly", `{"schema":1,` + green + `,"last_run":{"result":"fail","at":"2026-12-10T11:00:00Z"}}`, StatusFail},
		{"inconclusive", `{"schema":1,` + green + `,"last_run":{"result":"inconclusive","at":"2026-12-10T11:00:00Z"}}`, StatusFail},
		{"never green", `{"schema":1}`, StatusFail},
		{"inconclusive before first green", `{"last_run":{"result":"inconclusive","at":"2026-12-10T11:00:00Z"}}`, StatusFail},
		{"stale", `{"schema":1,"last_green":{"at":"2026-12-05T10:00:00Z"}}`, StatusSkip},
	} {
		if err := os.WriteFile(ledger, []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
		got := checkFullSuiteAt(dir, ledger, now)
		var wantReason StatusReason
		if tc.name == "stale" {
			wantReason = ReasonStale
		}
		if got.Status != tc.want || got.StatusReason != wantReason {
			t.Errorf("%s: got %v/%v, want %v/%v (%s)", tc.name, got.Status, got.StatusReason, tc.want, wantReason, got.Message)
		}
	}
	if got := checkFullSuiteAt(t.TempDir(), ledger, now); got.Status != StatusSkip {
		t.Errorf("a project without the suite script must skip, got %v", got.Status)
	}
}
