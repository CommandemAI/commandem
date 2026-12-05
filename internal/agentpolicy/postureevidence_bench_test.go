package agentpolicy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Measurement (Mission m-9f0d252a): the gate calls PostureEvidence.Reassert on
// every permission request once it has allowed a posture change. Reassert reads
// the whole audit log and builds a set of its lines. The live policy_audit.jsonl
// is about 47.5 MB and 61,415 lines, so this builds a synthetic log of that size
// in a temp dir (never the real support dir) and times one Reassert. It is a
// benchmark, not a test: building the file costs about a second, so it stays out
// of the normal suite. Run:
//
//	go test ./internal/agentpolicy -run XXX -bench ReassertLargeAuditLog -benchmem
func BenchmarkReassertLargeAuditLog(b *testing.B) {
	dir := b.TempDir()
	audit := filepath.Join(dir, "policy_audit.jsonl")
	flags := filepath.Join(dir, "posture_flags.jsonl")

	const lines = 60000
	pad := strings.Repeat("x", 640) // about 775 bytes a line, 46 MB in all
	var sb strings.Builder
	sb.Grow(lines * 800)
	for i := 0; i < lines; i++ {
		fmt.Fprintf(&sb, `{"ts":"2026-12-04T05:00:00Z","v":2,"id":"id-%d","tool":"Bash","preview":"%s","decision":"allow","cause":"mode_full"}`+"\n", i, pad)
	}
	if err := os.WriteFile(audit, []byte(sb.String()), 0o600); err != nil {
		b.Fatal(err)
	}
	fi, _ := os.Stat(audit)
	b.Logf("synthetic audit log: %.1f MB, %d lines", float64(fi.Size())/1e6, lines)

	e := NewPostureEvidence(audit, flags)
	// One recorded allow, so Reassert has evidence to check (RecordAllow appends
	// its row to the big log).
	if err := e.RecordAllow(PostureCall{ID: "tu1", Agent: "claude", Files: []string{"policy.toml"}},
		[]byte(`{"id":"tu1","decision":"allow","cause":"gate_control"}`)); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.Reassert()
	}
}
