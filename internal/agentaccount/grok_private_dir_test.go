package agentaccount

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A normal grok install leaves ~/.grok at 0755. The 0700 requirement stays
// (the directory holds the sign-in token and session transcripts), but the
// refusal must tell the owner the exact fix, and nothing may chmod for them.
func TestGrokLoosePrivateDirRefusalNamesTheFix(t *testing.T) {
	f := grokPrepR1New(t)
	dir := filepath.Join(f.home, ".grok")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	_, err := Resolve("grok", "")
	if err == nil || !strings.Contains(err.Error(), "chmod 700 "+dir) {
		t.Fatalf("refusal must name `chmod 700 %s`, got %v", dir, err)
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0755 {
		t.Fatalf("directory mode was changed automatically: %v", info.Mode().Perm())
	}
}

func TestGrokStatusReportsLoosePrivateDir(t *testing.T) {
	f := grokPrepR1New(t)
	dir := filepath.Join(f.home, ".grok")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	report := GrokStatus("").Report("grok", "")
	if report["state_dir_private"] != false || report["fix"] != "chmod 700 "+dir {
		t.Fatalf("report = %+v, want state_dir_private=false and the chmod fix", report)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if _, present := GrokStatus("").Report("grok", "")["fix"]; present {
		t.Fatal("private directory must not carry a fix")
	}
}
