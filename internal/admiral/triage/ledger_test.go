package triage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestAuditLedgerRecordsAndCounts(t *testing.T) {
	root := t.TempDir()
	ledger := NewLedger(root)
	since := time.Date(2026, 11, 26, 18, 30, 0, 0, time.FixedZone("fixture", -5*60*60))
	records := []AuditRecord{
		auditFixture("1", "claude", AuditEscalate, since.Add(-time.Nanosecond)),
		auditFixture("2", "codex", AuditBatch, since),
		auditFixture("3", "antigravity", AuditDismiss, since.Add(time.Minute)),
		auditFixture("4", "claude", AuditAutoAction, since.Add(2*time.Minute)),
		auditFixture("5", "codex", AuditEscalate, since.Add(3*time.Minute)),
	}
	for _, record := range records {
		if err := ledger.Record(record); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "admiral", "triage.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read persisted triage audit: %v", err)
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	if len(lines) != len(records) || !bytes.HasSuffix(data, []byte("\n")) {
		t.Fatalf("want %d complete JSONL records, got %d", len(records), len(lines))
	}
	for i, line := range lines {
		var actual AuditRecord
		if err := json.Unmarshal(line, &actual); err != nil {
			t.Fatal(err)
		}
		want := records[i]
		want.SchemaVersion, want.At = 1, want.At.UTC()
		if actual != want {
			t.Errorf("record %d = %+v, want %+v", i, actual, want)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("ledger permissions = %o, want 600", info.Mode().Perm())
	}
	want := AuditCounts{Escalated: 1, Batched: 1, Dismissed: 1, AutoActioned: 1}
	counts, err := NewLedger(root).CountsSince(since)
	if err != nil || counts != want {
		t.Fatalf("counts = %+v, %v; want %+v", counts, err, want)
	}
}

func TestAuditLedgerRetriesAreIdempotent(t *testing.T) {
	ledger := NewLedger(t.TempDir())
	record := auditFixture("retry", "codex", AuditBatch, time.Now().UTC())
	errs := make(chan error, 12)
	var writers sync.WaitGroup
	for range cap(errs) {
		writers.Go(func() { errs <- ledger.Record(record) })
	}
	writers.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	changed := record
	changed.Evidence = "different reason"
	if err := ledger.Record(changed); !errors.Is(err, ErrAuditConflict) {
		t.Errorf("conflicting decision = %v, want ErrAuditConflict", err)
	}
	counts, err := ledger.CountsSince(time.Time{})
	if err != nil || counts != (AuditCounts{Batched: 1}) {
		t.Fatalf("counts = %+v, %v; want one batch decision", counts, err)
	}
}

func TestAuditLedgerUnreadableEvidenceDoesNotCountOrAppend(t *testing.T) {
	for _, fault := range []string{"malformed", "unknown schema", "incomplete record"} {
		t.Run(fault, func(t *testing.T) {
			root := t.TempDir()
			ledger := NewLedger(root)
			path := filepath.Join(root, "admiral", "triage.jsonl")
			counts, err := ledger.CountsSince(time.Time{})
			if err != nil || counts != (AuditCounts{}) {
				t.Fatalf("missing ledger = %+v, %v", counts, err)
			}
			if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
				t.Fatalf("read of missing ledger created state: %v", err)
			}
			valid := auditFixture("1", "claude", AuditEscalate, time.Now().UTC())
			if err := ledger.Record(valid); err != nil {
				t.Fatal(err)
			}
			file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			line := "broken json\n"
			switch fault {
			case "unknown schema":
				line = `{"schema_version":99}` + "\n"
			case "incomplete record":
				line = `{"schema_version":1,"id":"123"}` + "\n"
			}
			if _, err := fmt.Fprint(file, line); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if counts, err := ledger.CountsSince(time.Time{}); counts != (AuditCounts{}) || err == nil {
				t.Errorf("bad ledger counts = %+v, %v; want error and no partial counts", counts, err)
			}
			valid.ID = "2"
			if err := ledger.Record(valid); err == nil {
				t.Error("appended a decision to a ledger with unreadable evidence")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("unreadable evidence changed: %v", err)
			}
		})
	}
}

func TestAuditLedgerRefusesIncompleteDecision(t *testing.T) {
	ledger := NewLedger(t.TempDir())
	record := auditFixture("", "codex", AuditDismiss, time.Now().UTC())
	if err := ledger.Record(record); err == nil {
		t.Fatal("recorded a decision without a stable ID")
	}
}

func auditFixture(id, provider string, verdict AuditVerdict, at time.Time) AuditRecord {
	return AuditRecord{
		ID: id, ItemID: "fixture/" + provider + "/" + id,
		At: at, Rule: "fixture-rule", Verdict: verdict, Evidence: "Recorded fixture reason",
	}
}
