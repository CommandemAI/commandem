package termshare

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEvidenceSaveRedactsCapsAndPrunes(t *testing.T) {
	isolate(t)
	t.Setenv("COMMANDEM_NO_REDACT", "1")
	big := strings.Repeat("y", 100) + "\n"
	out := strings.Repeat(big, 1000) + "TOKEN=" + fakeToken + "\n"
	h, err := SaveEvidence("App", EvidenceInput{Command: "go test " + fakeToken, Exit: 1, DurationMS: 12400, Cwd: "/x", Output: out})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(EvidenceDir(), h.ID+".txt")
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", err, st)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), fakeToken) {
		t.Fatal("secret stored")
	}
	if len(raw) > MaxEvidenceBytes+4096 || !h.Truncated || h.Redactions < 2 || h.Exit != 1 {
		t.Fatalf("caps/redaction: len=%d %+v", len(raw), h)
	}
	got, text, err := LoadEvidence("App", h.ID)
	if err != nil || got.Command == "" || !strings.Contains(text, "[redacted") {
		t.Fatalf("%v %+v", err, got)
	}
	if _, _, err := LoadEvidence("Other", h.ID); err == nil {
		t.Fatal("evidence readable from another project")
	}
	if _, _, err := LoadEvidence("App", "../../etc/passwd"); err == nil {
		t.Fatal("path id accepted")
	}

	// Prune: count cap keeps the newest, age cap drops old files.
	dir := EvidenceDir()
	now := time.Now()
	for i := 0; i < 205; i++ {
		p := filepath.Join(dir, fmt.Sprintf("te-%016x.txt", i))
		_ = os.WriteFile(p, []byte("{}\n"), 0o600)
		_ = os.Chtimes(p, now.Add(-time.Duration(i+1)*time.Minute), now.Add(-time.Duration(i+1)*time.Minute))
	}
	old := filepath.Join(dir, "te-ffffffffffffffff.txt")
	_ = os.WriteFile(old, []byte("{}\n"), 0o600)
	_ = os.Chtimes(old, now.Add(-100*24*time.Hour), now.Add(-100*24*time.Hour))
	if _, err := SaveEvidence("App", EvidenceInput{Output: "x"}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 200 {
		t.Fatalf("want %d files, got %d", 200, len(entries))
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("expired evidence kept")
	}
	if _, err := os.Stat(filepath.Join(dir, "te-0000000000000000.txt")); err != nil {
		t.Fatal("the newest file was pruned")
	}
}
