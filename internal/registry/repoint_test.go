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
	// A TOML LITERAL string (single quotes) takes no escape processing --
	// the TOML spec itself recommends it for exactly this case ("useful for
	// Windows paths"). A double-quoted string here broke natively on
	// Windows (2026-10-15): t.TempDir()'s backslashes made the TOML
	// decoder read e.g. "\O" as the start of a \uXXXX escape and fail to
	// parse the fixture at all, never reaching the behavior under test.
	os.WriteFile(filepath.Join(dir, "commandem.toml"),
		[]byte("name = \"Moved\"\nworking_dir = '"+stale+"'\n"), 0o644)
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
	// Literal (single-quoted) TOML string: see the matching comment in
	// TestLoadManifestSelfHealsStaleAbsoluteWorkingDir above.
	os.WriteFile(filepath.Join(dir, "commandem.toml"),
		[]byte("name = \"Cross\"\nworking_dir = '"+elsewhere+"'\n"), 0o644)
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

// Repoint hygiene: a STALE absolute in-repo working_dir (the folder was moved)
// normalizes to "." (the Samplehome field bug); a REDUNDANT self-reference also
// normalizes; a relative subpath and a LIVE cross-pointer are left untouched.
func TestNormalizeManifestWorkingDir(t *testing.T) {
	write := func(dir, wd string) string {
		p := filepath.Join(dir, "commandem.toml")
		// Literal (single-quoted) TOML string: see the matching comment in
		// TestLoadManifestSelfHealsStaleAbsoluteWorkingDir above -- wd is
		// sometimes a t.TempDir() path, which contains backslashes on
		// Windows.
		os.WriteFile(p, []byte("name = \"P\"\nworking_dir = '"+wd+"'\ncheck_command = \"go test ./...\"\n"), 0o644)
		return p
	}
	getWD := func(dir string) string { f, _ := ReadManifestFields(dir); return f.WorkingDir }

	// Stale (points at a gone dir) -> "."
	d1 := t.TempDir()
	write(d1, filepath.Join(t.TempDir(), "gone", "old"))
	if ch, err := NormalizeManifestWorkingDir(d1); err != nil || !ch || getWD(d1) != "." {
		t.Fatalf("stale: changed=%v err=%v wd=%q", ch, err, getWD(d1))
	}
	// comment/other keys preserved
	raw, _ := os.ReadFile(filepath.Join(d1, "commandem.toml"))
	if !strings.Contains(string(raw), "check_command") {
		t.Error("other keys not preserved")
	}
	// Redundant self-reference -> "."
	d2 := t.TempDir()
	write(d2, d2)
	if ch, _ := NormalizeManifestWorkingDir(d2); !ch || getWD(d2) != "." {
		t.Fatalf("redundant self-ref should normalize, wd=%q", getWD(d2))
	}
	// Relative subpath -> untouched
	d3 := t.TempDir()
	write(d3, "src")
	if ch, _ := NormalizeManifestWorkingDir(d3); ch || getWD(d3) != "src" {
		t.Fatalf("relative subpath must be left alone, wd=%q", getWD(d3))
	}
	// Live cross-pointer -> untouched
	d4 := t.TempDir()
	other := t.TempDir()
	write(d4, other)
	if ch, _ := NormalizeManifestWorkingDir(d4); ch {
		t.Fatal("a live cross-pointer must be left alone")
	}
	// Already "." -> no-op
	d5 := t.TempDir()
	write(d5, ".")
	if ch, _ := NormalizeManifestWorkingDir(d5); ch {
		t.Fatal("'.' should be a no-op")
	}
}
