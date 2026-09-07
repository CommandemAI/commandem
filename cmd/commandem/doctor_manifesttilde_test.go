package main

import (
	"os"
	"path/filepath"
	"testing"
)

// readInRepoWorkingDir must EXPAND a "~/..." manifest value before deciding
// whether it is absolute.
//
// filepath.IsAbs("~/x") is false, so a tilde path used to be JOINED to the repo
// dir -- "/Users/me/Code/Proj/~/Code/Proj" -- which exists nowhere. doctor then
// reported permanent "in-repo manifest is stale" drift it called UNFIXABLE, and
// its suggested fix was wrong. Found in the field 2026-09-06 (Oralbiome, whose
// manifest says working_dir = "~/Code/Oralbiome" -- an entirely idiomatic value).
func TestReadInRepoWorkingDirExpandsTilde(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir")
	}
	dir := t.TempDir()
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// The regression: a tilde path resolves under HOME, never under the repo.
	write("working_dir = \"~/Code/Demo\"\n")
	got := readInRepoWorkingDir(dir)
	want := filepath.Join(home, "Code", "Demo")
	if got != want {
		t.Fatalf("tilde manifest: got %q, want %q", got, want)
	}
	if filepath.Dir(got) == dir {
		t.Fatalf("tilde path was joined to the repo dir -- the original bug: %q", got)
	}

	// A bare "~" expands to home itself.
	write("working_dir = \"~\"\n")
	if got := readInRepoWorkingDir(dir); got != home {
		t.Fatalf("bare tilde: got %q, want %q", got, home)
	}

	// UNCHANGED behavior: "." still means "the dir this manifest lives in".
	// This is the case the join exists for, and it must not regress.
	write("working_dir = \".\"\n")
	if got := readInRepoWorkingDir(dir); got != filepath.Clean(dir) {
		t.Fatalf("dot manifest: got %q, want %q", got, filepath.Clean(dir))
	}

	// UNCHANGED: an already-absolute path passes through untouched.
	write("working_dir = \"/tmp/somewhere\"\n")
	if got := readInRepoWorkingDir(dir); got != "/tmp/somewhere" {
		t.Fatalf("absolute manifest: got %q, want /tmp/somewhere", got)
	}
}
