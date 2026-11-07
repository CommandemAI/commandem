package quick

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditScriptBoundaryDoesNotExposeCredentialFragments(t *testing.T) {
	for _, tc := range []struct{ name, tail, fragment string }{
		{"aws", "AKIA" + strings.Repeat("A", 16), "AKIAAAAA"},
		{"github", "ghp_" + strings.Repeat("a", 36), "ghp_aaaa"},
		{"private-key", "-----BEGIN RSA " + "PRIVATE KEY-----\n" + strings.Repeat("encoded-fixture", 2000) + "\n-----END RSA PRIVATE KEY-----", "encoded-fixture"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_NO_REDACT", "")
			dir := t.TempDir()
			path := filepath.Join(dir, "output")
			prefix := strings.Repeat("x", MaxScriptOutputBytes-12) + "\n"
			if tc.name == "private-key" {
				prefix = "safe line\n"
			}
			if err := os.WriteFile(path, []byte(prefix+tc.tail+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			res := RunScript(context.Background(), dir, "cat output", time.Second)
			if res.Error != "" || res.ExitCode != 0 {
				t.Fatal("owned output producer failed")
			}
			if strings.Contains(res.Output, tc.fragment) {
				t.Error("truncated output exposed a credential fragment")
			}
			if !res.Truncated {
				t.Error("capture truncation not disclosed")
			}
		})
	}
}

func TestAuditScriptRedactionOptOutRemainsOwnerControlled(t *testing.T) {
	t.Setenv("COMMANDEM_NO_REDACT", "1")
	dir := t.TempDir()
	raw := strings.Repeat("x", MaxScriptOutputBytes-12) + "\nAKIA" + strings.Repeat("A", 16)
	if err := os.WriteFile(filepath.Join(dir, "output"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	res := RunScript(context.Background(), dir, "cat output", time.Second)
	if res.Output != raw[:MaxScriptOutputBytes] || !res.Truncated {
		t.Error("explicit owner redaction opt-out changed")
	}
}
