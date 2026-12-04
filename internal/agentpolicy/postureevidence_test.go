package agentpolicy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newEvidence(t *testing.T) (*PostureEvidence, string, string) {
	t.Helper()
	dir := t.TempDir()
	audit, flags := filepath.Join(dir, "policy_audit.jsonl"), filepath.Join(dir, "posture_flags.jsonl")
	return NewPostureEvidence(audit, flags), audit, flags
}

func TestPostureEvidenceRecordsAuditAndFlagsBeforeTheAllow(t *testing.T) {
	e, audit, flags := newEvidence(t)
	err := e.RecordAllow(PostureCall{ID: "tu1", Project: "p", Agent: "claude", Tool: "Bash", Files: []string{"policy.toml", "settings.toml"}},
		[]byte(`{"id":"tu1","cause":"gate_control"}`))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(audit)
	f, _ := os.ReadFile(flags)
	if !strings.Contains(string(a), `"gate_control"`) || strings.Count(string(f), "\n") != 2 ||
		!strings.Contains(string(f), `"id":"tu1:policy.toml"`) || !strings.Contains(string(f), `"agent":"claude"`) {
		t.Fatalf("audit %q flags %q", a, f)
	}
}

// An allowed command may erase the very evidence of itself.
func TestPostureEvidenceIsRestoredAfterTheShellErasesIt(t *testing.T) {
	e, audit, flags := newEvidence(t)
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy_audit.jsonl"}}, []byte(`{"id":"tu1"}`)); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(audit)
	_ = os.Remove(flags)
	e.Reassert()
	a, _ := os.ReadFile(audit)
	f, _ := os.ReadFile(flags)
	if !strings.Contains(string(a), `"tu1"`) || !strings.Contains(string(f), `"id":"tu1:policy_audit.jsonl"`) {
		t.Fatalf("evidence not restored: audit %q flags %q", a, f)
	}
	// Idempotent: a second pass adds nothing.
	e.Reassert()
	if again, _ := os.ReadFile(flags); string(again) != string(f) {
		t.Fatalf("reassert duplicated a flag: %q", again)
	}
}

// A truncated (not deleted) audit log is restored too.
func TestPostureEvidenceRestoresATruncatedAuditLog(t *testing.T) {
	e, audit, _ := newEvidence(t)
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}}, []byte(`{"id":"tu1"}`)); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(audit, 0); err != nil {
		t.Fatal(err)
	}
	e.Reassert()
	if a, _ := os.ReadFile(audit); !strings.Contains(string(a), `"tu1"`) {
		t.Fatalf("truncated audit not restored: %q", a)
	}
}

// Fail closed: a write that cannot happen is an error the caller turns into a refusal.
func TestPostureEvidenceFailsClosedWhenTheFlagCannotBeWritten(t *testing.T) {
	e, audit, flags := newEvidence(t)
	if err := os.Mkdir(flags, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}}, []byte(`{"id":"tu1"}`)); err == nil {
		t.Fatal("an unrecordable posture change must return an error")
	}
	if a, _ := os.ReadFile(audit); len(a) != 0 {
		t.Fatalf("no audit row should claim an allow that was refused: %q", a)
	}
}

func TestPostureEvidenceFailsClosedWhenTheAuditCannotBeWritten(t *testing.T) {
	e, audit, _ := newEvidence(t)
	if err := os.Mkdir(audit, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}}, []byte(`{"id":"tu1"}`)); err == nil {
		t.Fatal("a failed audit append must return an error")
	}
}

// Review round 2 (N2): a same-length in-place rewrite defeats size and
// id-substring checks. Each remembered line is checked verbatim, restored with
// its ORIGINAL timestamp, and followed by a visible marker.
func TestPostureEvidenceRestoresASameLengthRewriteOfBothFiles(t *testing.T) {
	e, audit, flags := newEvidence(t)
	auditLine := []byte(`{"id":"tu1","ts":"2026-12-04T05:00:00Z","decision":"allow","cause":"gate_control"}`)
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}}, auditLine); err != nil {
		t.Fatal(err)
	}
	origFlags, _ := os.ReadFile(flags)
	// Overwrite each file in place with same-length garbage (what `dd` or a
	// scripted rewrite does): the id and the size both survive.
	for _, p := range []string{audit, flags} {
		raw, _ := os.ReadFile(p)
		forged := []byte(strings.Repeat("x", len(raw)-1) + "\n")
		if err := os.WriteFile(p, forged, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.Reassert()
	a, _ := os.ReadFile(audit)
	f, _ := os.ReadFile(flags)
	if !strings.Contains(string(a), string(auditLine)) {
		t.Fatalf("the original audit line (with its original timestamp) was not restored: %q", a)
	}
	if !strings.Contains(string(f), strings.TrimSpace(string(origFlags))) {
		t.Fatalf("the original flag line was not restored: %q", f)
	}
	if !strings.Contains(string(a), `"restored":true`) || !strings.Contains(string(f), `"restored":true`) {
		t.Fatalf("a restoration must leave a visible marker: audit %q flags %q", a, f)
	}
}

// Round 3: a prefix on every line, or any substring-preserving edit, must not
// satisfy the check: evidence is present only as an exact whole line.
func TestPostureEvidenceRestoresLinesEditedByAPrefix(t *testing.T) {
	e, audit, flags := newEvidence(t)
	auditLine := `{"id":"tu1","ts":"2026-12-04T05:00:00Z","decision":"allow","cause":"gate_control"}`
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}}, []byte(auditLine)); err != nil {
		t.Fatal(err)
	}
	origFlags, _ := os.ReadFile(flags)
	flagLine := strings.TrimSpace(string(origFlags))
	for _, p := range []string{audit, flags} {
		raw, _ := os.ReadFile(p)
		var out []string
		for _, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
			out = append(out, "X"+l+"X") // every original byte is still there, as a substring
		}
		if err := os.WriteFile(p, []byte(strings.Join(out, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.Reassert()
	for path, want := range map[string]string{audit: auditLine, flags: flagLine} {
		raw, _ := os.ReadFile(path)
		found := false
		for _, l := range strings.Split(string(raw), "\n") {
			if l == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: the exact original line was not restored after a prefix edit:\n%s", filepath.Base(path), raw)
		}
	}
}
