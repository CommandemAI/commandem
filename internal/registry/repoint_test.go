package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// A home-collapsed working_dir in an in-repo manifest must EXPAND, never get
// joined onto repoPath (the "repointing messes up the path and adds it twice"
// field bug: `<repoPath>/~/Code/x`).
func TestLoadManifestExpandsTildeWorkingDir(t *testing.T) {
	home, _ := os.UserHomeDir()
	target := filepath.Join(home, "Code", "Projectv")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "commandem.toml"),
		[]byte("name = \"Repro\"\nworking_dir = \"~/Code/Projectv\"\n"), 0o644)
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if strings.Contains(cfg.WorkingDir, "~") {
		t.Fatalf("tilde survived (doubled path): %q", cfg.WorkingDir)
	}
	// The target dir may not exist on the test box, so the self-heal branch may
	// send it to repoPath -- either the clean expansion OR repoPath is correct;
	// what must NEVER happen is the joined garbage.
	if cfg.WorkingDir != support.ExpandHome("~/Code/Projectv") && cfg.WorkingDir != filepath.Clean(dir) {
		// If ~/Code/Projectv exists it stays; else it heals to dir. Both clean.
		if _, err := os.Stat(target); err == nil {
			t.Fatalf("expected %q, got %q", target, cfg.WorkingDir)
		}
	}
	if cfg.WorkingDir != filepath.Clean(cfg.WorkingDir) {
		t.Fatalf("not clean: %q", cfg.WorkingDir)
	}
}

// Repoint of a MOVED folder: the manifest carries a stale absolute self-path,
// but the folder now lives elsewhere. LoadManifest must resolve to the folder
// it was pointed at (repoPath), not the dead path.
func TestLoadManifestSelfHealsStaleAbsoluteWorkingDir(t *testing.T) {
	dir := t.TempDir() // the NEW location the folder was moved to
	stale := filepath.Join(t.TempDir(), "gone", "OldName")
	os.WriteFile(filepath.Join(dir, "commandem.toml"),
		[]byte("name = \"Moved\"\nworking_dir = \""+stale+"\"\n"), 0o644)
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if cfg.WorkingDir != filepath.Clean(dir) {
		t.Fatalf("repoint failed: working_dir = %q, want the pointed-at folder %q", cfg.WorkingDir, dir)
	}
}

// A legitimate cross-pointer to an EXISTING directory is preserved.
func TestLoadManifestKeepsLiveCrossPointer(t *testing.T) {
	dir := t.TempDir()
	elsewhere := t.TempDir() // exists
	os.WriteFile(filepath.Join(dir, "commandem.toml"),
		[]byte("name = \"Cross\"\nworking_dir = \""+elsewhere+"\"\n"), 0o644)
	cfg, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if cfg.WorkingDir != filepath.Clean(elsewhere) {
		t.Fatalf("live cross-pointer not preserved: got %q, want %q", cfg.WorkingDir, elsewhere)
	}
}

// A rename must sync the in-repo manifest's name (comment-preservingly), so a
// later repoint/re-add resolves to the SAME project instead of resurrecting the
// old name as a duplicate (the Project7/scarcrux-project7 field bug).
func TestUpdateManifestNameSyncsAndPreservesComments(t *testing.T) {
	dir := t.TempDir()
	mp := filepath.Join(dir, "commandem.toml")
	body := "# my project\nname = \"Project7\"\nworking_dir = \".\"\ncheck_command = \"go test ./...\"\n"
	os.WriteFile(mp, []byte(body), 0o644)

	changed, err := UpdateManifestName(dir, "scarcrux-project7")
	if err != nil {
		t.Fatalf("UpdateManifestName: %v", err)
	}
	if !changed {
		t.Fatal("expected the manifest to change")
	}
	raw, _ := os.ReadFile(mp)
	s := string(raw)
	if !strings.Contains(s, "name = \"scarcrux-project7\"") {
		t.Errorf("name not synced:\n%s", s)
	}
	if strings.Contains(s, "\"Project7\"") {
		t.Errorf("old name survived:\n%s", s)
	}
	if !strings.Contains(s, "# my project") ||
		!strings.Contains(s, "check_command") {
		t.Errorf("comments/other keys not preserved:\n%s", s)
	}
	// Idempotent + no-op when already in sync.
	if changed, _ := UpdateManifestName(dir, "scarcrux-project7"); changed {
		t.Error("second sync should be a no-op")
	}
}

// A registry-only project (no in-repo manifest) is a clean no-op, never an error.
func TestUpdateManifestNameNoManifestIsNoOp(t *testing.T) {
	changed, err := UpdateManifestName(t.TempDir(), "whatever")
	if err != nil || changed {
		t.Fatalf("want (false,nil), got (%v,%v)", changed, err)
	}
}
