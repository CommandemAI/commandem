package lanepark

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
)

func isolateParkHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", "")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("POLARIS_SUPPORT_DIR", "")
	dir := filepath.Join(home, "support")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, FileName)
}

func TestParkUntilExpiresAndConditionHolds(t *testing.T) {
	path := isolateParkHome(t)
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	until := now.Add(time.Hour).Format(time.RFC3339)
	got, err := Set(path, Park{Key: "claude@abc", Until: until, Reason: "standing down", By: "admiral"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Active(now) || got.Active(now.Add(2*time.Hour)) {
		t.Fatalf("time park active window: %+v", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 0600", info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(raw, []byte(`"schema": 1`)) {
		t.Fatalf("stored file: %v %s", err, raw)
	}
	cond, err := Set(path, Park{Key: "Claude@ABC", Condition: "owner answers", Reason: "still waiting"}, now)
	if err != nil {
		t.Fatal(err)
	}
	parks, err := Read(path)
	if err != nil || len(parks) != 1 || parks[0].Condition != "owner answers" {
		t.Fatalf("replace = %+v %v", parks, err)
	}
	if !cond.Active(now.Add(48 * time.Hour)) {
		t.Fatal("a condition expired with the clock")
	}
	ok, err := Clear(path, "claude@abc")
	if err != nil || !ok {
		t.Fatalf("clear = %v %v", ok, err)
	}
	parks, err = Read(path)
	if err != nil || len(parks) != 0 {
		t.Fatalf("after clear = %+v %v", parks, err)
	}
	ok, err = Clear(path, "claude@abc")
	if err != nil || ok {
		t.Fatalf("second clear = %v %v", ok, err)
	}
}

func TestSetRefusesANewerSchemaAndQuarantinesCorrupt(t *testing.T) {
	path := isolateParkHome(t)
	raw := []byte("{\"schema\":2,\"parks\":[]}\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Set(path, Park{Key: "k", Reason: "r", Condition: "c"}, time.Now())
	if !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("newer = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatalf("newer schema was rewritten: %s", after)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Set(path, Park{Key: "k", Reason: "r", Until: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatal(err)
	}
	parks, err := Read(path)
	if err != nil || len(parks) != 1 || parks[0].Key != "k" {
		t.Fatalf("rewritten after quarantine = %+v %v", parks, err)
	}
}

func TestWriteAtomicFaultLeavesNoParkFile(t *testing.T) {
	path := isolateParkHome(t)
	t.Setenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE", FileName)
	_, err := Set(path, Park{Key: "k", Reason: "r", Condition: "c"}, time.Now())
	if err == nil {
		t.Fatal("injected fault wrote the park")
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("fault left %s: %v", path, statErr)
	}
}

func TestStampSkipsOnlyTheParkedLane(t *testing.T) {
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	parks := []Park{{
		Key: "claude-3", Until: now.Add(time.Hour).Format(time.RFC3339), Reason: "standing down",
	}}
	lanes := []rules.AdmIdleLane{
		{Key: "addr-1", Name: "claude-3", Project: "P", IdleSince: now.Add(-time.Hour)},
		{Key: "addr-2", Name: "claude-4", Project: "P", IdleSince: now.Add(-time.Hour)},
	}
	Stamp(lanes, parks, now)
	work := []rules.AdmReadyWork{{Project: "P", Count: 1, Top: "write the fix", Mission: "Ship it"}}
	got := rules.IdleLaneTriggers(now, 0, lanes, work)
	if len(got) != 1 || !bytes.Contains([]byte(got[0].Evidence), []byte("claude-4")) || bytes.Contains([]byte(got[0].Evidence), []byte("claude-3")) {
		t.Fatalf("stamped wake = %+v", got)
	}
}
