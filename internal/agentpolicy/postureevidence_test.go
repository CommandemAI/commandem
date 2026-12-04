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
