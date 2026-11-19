package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/codescan"
)

func TestAuditCodescanGitFailurePreservesFindings(t *testing.T) {
	dir := roleFixture(t, "")
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "unsafe.py"), []byte("import os\nos.system(user_input)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "add", ".").CombinedOutput(); err != nil {
		t.Fatalf("index: %v %s", err, out)
	}
	code, out, diag := roleVerb(t, "codescan", "role-fixture", "--json")
	if code != 0 || len(codescan.LoadState().Projects["role-fixture"].Findings) == 0 {
		t.Fatalf("full scan fixture not measured: %d %s %s", code, out, diag)
	}
	before := codescan.LoadState().Projects["role-fixture"]
	if err := os.WriteFile(filepath.Join(dir, ".git", "index"), []byte("broken index"), 0600); err != nil {
		t.Fatal(err)
	}
	_, out, diag = roleVerb(t, "codescan", "role-fixture", "--diff", "--json")
	if !strings.Contains(out, `"error"`) {
		t.Errorf("failed Git diff appears successful: %s %s", out, diag)
	}
	after := codescan.LoadState().Projects["role-fixture"]
	if len(after.Findings) != len(before.Findings) || !after.ScannedAt.Equal(before.ScannedAt) {
		t.Error("failed diff scan overwrote last-good findings")
	}
}
