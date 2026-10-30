package agentaccount

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// EXPERIMENTAL (Mission m-0dbd288f grok-signin follow-up): grok has no
// status/whoami command (verified against the installed 1.0.62 --help,
// `doctor --json`, and `inspect --json`), so GrokStatus is a stat of the
// documented credential cache path (~/.grok/docs/user-guide/02-
// authentication.md, "Credential storage": `<GROK_HOME>/auth.json`) --
// existence and mtime ONLY, never an open or a read of its contents.

func TestGrokStatusExplicitHomeCredentialPresent(t *testing.T) {
	home := t.TempDir()
	before := time.Now().Add(-time.Hour)
	authPath := filepath.Join(home, "auth.json")
	if err := os.WriteFile(authPath, []byte(`{"secret":"never-read"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(authPath, before, before); err != nil {
		t.Fatal(err)
	}
	s := GrokStatus(home)
	if s.LoggedIn == nil || !*s.LoggedIn {
		t.Fatalf("GrokStatus(present) = %+v, want logged_in=true", s)
	}
	if s.Method != "credential_file" {
		t.Fatalf("GrokStatus(present).Method = %q", s.Method)
	}
	if s.Evidence == "" || s.Evidence == "no_status_command" {
		t.Fatalf("GrokStatus(present).Evidence = %q, want an mtime-bearing value", s.Evidence)
	}
	if s.BillingKind != "unknown" {
		t.Fatalf("GrokStatus must never claim a billing kind it cannot observe: %q", s.BillingKind)
	}
}

func TestGrokStatusExplicitHomeCredentialAbsent(t *testing.T) {
	home := t.TempDir()
	s := GrokStatus(home)
	if s.LoggedIn == nil || *s.LoggedIn {
		t.Fatalf("GrokStatus(absent) = %+v, want logged_in=false", s)
	}
	if s.Evidence != "auth_json_absent" {
		t.Fatalf("GrokStatus(absent).Evidence = %q", s.Evidence)
	}
}

func TestGrokStatusExplicitHomeDirectoryAbsent(t *testing.T) {
	home := filepath.Join(t.TempDir(), "never-created")
	s := GrokStatus(home)
	if s.LoggedIn == nil || *s.LoggedIn {
		t.Fatalf("GrokStatus(no home dir) = %+v, want logged_in=false", s)
	}
	if s.Evidence != "home_directory_absent" {
		t.Fatalf("GrokStatus(no home dir).Evidence = %q", s.Evidence)
	}
}

// A symlinked auth.json is ambiguous (never a credential WE verified) --
// neither an existence nor an absence signal. Never guessed as signed in.
func TestGrokStatusAuthJSONSymlinkIsUnknown(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	if err := os.WriteFile(target, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, "auth.json")); err != nil {
		t.Fatal(err)
	}
	s := GrokStatus(home)
	if s.LoggedIn != nil {
		t.Fatalf("GrokStatus(symlink) = %+v, want unknown (nil LoggedIn)", s)
	}
}

// Never opens or reads auth.json's content -- proven by an unreadable
// (mode-0000) file still reading as "signed in" via Lstat alone, which would
// fail if this ever regressed to an Open/Read.
func TestGrokStatusNeverOpensCredentialFile(t *testing.T) {
	home := t.TempDir()
	authPath := filepath.Join(home, "auth.json")
	if err := os.WriteFile(authPath, []byte("{}"), 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(authPath, 0600) })
	s := GrokStatus(home)
	if s.LoggedIn == nil || !*s.LoggedIn {
		t.Fatalf("GrokStatus(unreadable) = %+v, want logged_in=true from Lstat alone", s)
	}
}

func TestGrokStatusFallsBackToAmbientGrokHomeEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GROK_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "auth.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	s := GrokStatus("")
	if s.LoggedIn == nil || !*s.LoggedIn {
		t.Fatalf("GrokStatus(\"\") with ambient GROK_HOME = %+v, want logged_in=true", s)
	}
}

func TestGrokStatusFallsBackToDocumentedDefault(t *testing.T) {
	t.Setenv("GROK_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	grokDir := filepath.Join(home, ".grok")
	if err := os.MkdirAll(grokDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(grokDir, "auth.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	s := GrokStatus("")
	if s.LoggedIn == nil || !*s.LoggedIn {
		t.Fatalf("GrokStatus(\"\") with no override = %+v, want logged_in=true from ~/.grok", s)
	}
}

func TestGrokStatusRefusesRelativeHome(t *testing.T) {
	s := GrokStatus("relative/path")
	if s.LoggedIn != nil {
		t.Fatalf("GrokStatus(relative) = %+v, want unknown", s)
	}
}
