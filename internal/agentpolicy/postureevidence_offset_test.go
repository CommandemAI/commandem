package agentpolicy

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The audit log is large and shared; Reassert runs on every request once the
// gate has allowed a posture change. These tests pin its cost and its
// correctness around the recorded offset.

func bigAuditLog(t *testing.T, lines, padBytes int) (string, string) {
	t.Helper()
	dir := t.TempDir()
	audit := filepath.Join(dir, "policy_audit.jsonl")
	pad := strings.Repeat("x", padBytes)
	var sb strings.Builder
	for i := 0; i < lines; i++ {
		fmt.Fprintf(&sb, `{"ts":"2026-12-04T05:00:00Z","v":2,"id":"id-%d","tool":"Bash","preview":"%s"}`+"\n", i, pad)
	}
	if err := os.WriteFile(audit, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return audit, filepath.Join(dir, "posture_flags.jsonl")
}

// Cost: with a 10 MB log written BEFORE the gate's allow, one Reassert must not
// read or allocate in proportion to the whole log. The whole-file read of the
// previous code allocates about 2x the log (about 20 MB, 13,000 allocations)
// per call; the region read allocates a few KB.
func TestPostureEvidenceReassertCostDoesNotScaleWithTheLog(t *testing.T) {
	audit, flags := bigAuditLog(t, 13000, 760)
	fi, _ := os.Stat(audit)
	e := NewPostureEvidence(audit, flags)
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}},
		[]byte(`{"id":"tu1","decision":"allow","cause":"gate_control"}`)); err != nil {
		t.Fatal(err)
	}
	if e.reads.confirm != 0 {
		t.Fatalf("unexpected full read before Reassert: %+v", e.reads)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	allocs := testing.AllocsPerRun(5, e.Reassert)
	runtime.ReadMemStats(&after)
	perCall := float64(after.TotalAlloc-before.TotalAlloc) / 6 // AllocsPerRun runs once extra
	if e.reads.confirm != 0 || e.reads.untrusted != 0 {
		t.Fatalf("Reassert fell back to a full read of the %.1f MB log: %+v", float64(fi.Size())/1e6, e.reads)
	}
	if perCall > float64(fi.Size())/20 || allocs > 500 {
		t.Fatalf("Reassert on a %.1f MB log allocated %.1f MB and %.0f objects per call; the cost must not scale with the log",
			float64(fi.Size())/1e6, perCall/1e6, allocs)
	}
}

// Evidence written after the recorded offset (other sessions keep appending) is
// found where it is: nothing is duplicated, nothing is marked restored.
func TestPostureEvidenceIsFoundAmongRowsWrittenAfterTheOffset(t *testing.T) {
	e, audit, flags := newEvidence(t)
	line := `{"id":"tu1","ts":"2026-12-04T05:00:00Z","decision":"allow"}`
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}}, []byte(line)); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(audit, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		fmt.Fprintf(f, `{"id":"other-%d"}`+"\n", i)
	}
	f.Close()
	e.Reassert()
	e.Reassert()
	if r := e.reads; r.region != 2 || r.untrusted != 0 || r.confirm != 0 {
		t.Fatalf("evidence written after the offset must be found by the region read alone: %+v", r)
	}
	raw, _ := os.ReadFile(audit)
	if n := strings.Count(string(raw), line); n != 1 {
		t.Fatalf("the line must stay exactly once, found %d", n)
	}
	if strings.Contains(string(raw), `"restored":true`) {
		t.Fatalf("nothing was lost, nothing must be marked restored: %q", raw)
	}
	if fl, _ := os.ReadFile(flags); strings.Contains(string(fl), `"restored":true`) {
		t.Fatalf("flag restored by mistake: %q", fl)
	}
}

// A tamper INSIDE the region (rows written after it do not hide it) is caught.
func TestPostureEvidenceTamperedInTheRegionIsRestored(t *testing.T) {
	e, audit, _ := newEvidence(t)
	line := `{"id":"tu1","ts":"2026-12-04T05:00:00Z","decision":"allow"}`
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}}, []byte(line)); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(audit, os.O_APPEND|os.O_WRONLY, 0o600)
	fmt.Fprintln(f, `{"id":"other"}`)
	f.Close()
	raw, _ := os.ReadFile(audit)
	// Every original byte of the line is still there, as a substring.
	forged := strings.Replace(string(raw), line, "X"+line+"X", 1)
	if err := os.WriteFile(audit, []byte(forged), 0o600); err != nil {
		t.Fatal(err)
	}
	e.Reassert()
	got, _ := os.ReadFile(audit)
	found := false
	for _, l := range strings.Split(string(got), "\n") {
		if l == line {
			found = true
		}
	}
	if !found {
		t.Fatalf("the original line was not restored after an in-region rewrite:\n%s", got)
	}
}

// Shrink: a log cut back below what this gate last wrote falls back to a full
// read (it is not the region any more) and the evidence is restored. The first
// case keeps the offset valid so only the shrink check can notice; the second
// cuts below the offset itself (an invalid offset).
func TestPostureEvidenceRestoresAfterTheLogShrinks(t *testing.T) {
	for _, tc := range []struct {
		name string
		cut  func(start, size int64) int64
	}{
		{"shrunk but offset still valid", func(start, size int64) int64 { return start + 10 }},
		{"cut below the offset", func(start, size int64) int64 { return 50 }},
	} {
		audit, flags := bigAuditLog(t, 200, 100)
		e := NewPostureEvidence(audit, flags)
		line := `{"id":"tu1","ts":"2026-12-04T05:00:00Z","decision":"allow"}`
		if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}}, []byte(line)); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(audit, tc.cut(e.region.start, e.region.size)); err != nil {
			t.Fatal(err)
		}
		e.Reassert()
		got, _ := os.ReadFile(audit)
		if !strings.Contains(string(got), line) || !strings.Contains(string(got), `"restored":true`) {
			t.Errorf("%s: a shrunk log must have the evidence restored with a marker:\n%.300s", tc.name, got)
		}
		if e.reads.untrusted < 1 {
			t.Errorf("%s: a shrunk log must not be read as the trusted region: %+v", tc.name, e.reads)
		}
	}
}

// Rotation: the log is moved away and a new file started (a different file).
func TestPostureEvidenceRestoresAfterTheLogIsRotated(t *testing.T) {
	audit, flags := bigAuditLog(t, 200, 100)
	e := NewPostureEvidence(audit, flags)
	line := `{"id":"tu1","ts":"2026-12-04T05:00:00Z","decision":"allow"}`
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}}, []byte(line)); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(audit, audit+".1"); err != nil {
		t.Fatal(err)
	}
	// the new log is larger than the old region, so size alone cannot tell
	if err := os.WriteFile(audit, []byte(strings.Repeat(`{"id":"fresh"}`+"\n", 5000)), 0o600); err != nil {
		t.Fatal(err)
	}
	e.Reassert()
	got, _ := os.ReadFile(audit)
	if !strings.Contains(string(got), line) || !strings.Contains(string(got), `"restored":true`) {
		t.Fatalf("a rotated log (a different file) must get the evidence restored:\n%.300s", got)
	}
	if e.reads.untrusted < 1 {
		t.Fatalf("a rotated log (a different file) must not be read as the trusted region: %+v", e.reads)
	}
}
