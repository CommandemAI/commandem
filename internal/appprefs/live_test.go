package appprefs

import (
	"os"
	"os/exec"
	"testing"
)

// Opt-in live check that the migration really reaches the menubar's
// preferences through cfprefsd, INCLUDING while the app is running -- the one
// property a unit test cannot establish, and the reason this writes via
// `defaults` instead of editing the plist.
//
// Skipped by default: it touches the real defaults domain. It uses
// commandem.homeHidden (a key that is normally absent) and deletes it again in
// a Cleanup, so it restores that key's state even if an assertion fails.
//
//	COMMANDEM_LIVE_PREFS_TEST=1 go test ./internal/appprefs/ -run Live -v
func TestLiveDefaultsRoundTrip(t *testing.T) {
	if os.Getenv("COMMANDEM_LIVE_PREFS_TEST") != "1" {
		t.Skip("set COMMANDEM_LIVE_PREFS_TEST=1 (writes the real defaults domain)")
	}
	t.Setenv("COMMANDEM_APPPREFS_ALLOW_REAL", "1")
	const key = "commandem.homeHidden"
	if _, exists := readDefault(key); exists {
		t.Skip("key already in use; refusing to overwrite real state")
	}
	t.Cleanup(func() { _ = exec.Command("defaults", "delete", Domain, key).Run() })

	if !writeDefault(key, "zzz-old\nkeep-me") {
		t.Fatal("seed write failed")
	}
	changed := RenameProject("zzz-old", "zzz-new")
	if len(changed) != 1 || changed[0] != key {
		t.Fatalf("expected %s to migrate, got %v", key, changed)
	}
	got, _ := readDefault(key)
	if got != "zzz-new\nkeep-me" {
		t.Fatalf("round trip wrong:\n  got  %q\n  want %q", got, "zzz-new\nkeep-me")
	}
}
