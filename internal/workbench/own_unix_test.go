//go:build darwin || linux

package workbench

import (
	"os"
	"path/filepath"
	"testing"
)

func ownFixture(t *testing.T) (supportDir, home, base, bench string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, supportDir = filepath.Join(root, "home"), filepath.Join(root, "support")
	base = filepath.Join(home, "Code", "fixture")
	bench = DirFor(base, "fixture", "worker")
	for _, dir := range []string{base, filepath.Dir(bench), filepath.Join(supportDir, "projects")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", supportDir)
	run(t, base, "init", "-q", "-b", "main")
	run(t, base, "commit", "--allow-empty", "-q", "-m", "base")
	if err := Create(base, bench, BranchFor("worker")); err != nil {
		t.Fatal(err)
	}
	return
}

func TestOwnWorkbenchWriteRequiresCreationRecord(t *testing.T) {
	supportDir, home, base, bench := ownFixture(t)
	target := filepath.Join(bench, "fixture.txt")
	if OwnWorkbenchWriteOK(supportDir, home, base, target) {
		t.Fatal("ordinary linked filesystem state was accepted without a creation record")
	}
	if err := RecordOwnWorkbench(supportDir, home, base, bench); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{base, bench} {
		if !OwnWorkbenchWriteOK(supportDir, home, scope, target) {
			t.Fatalf("creation record did not authorize an ordinary file for scope %s", scope)
		}
	}
	other := filepath.Join(home, "Code", "unrelated")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if OwnWorkbenchWriteOK(supportDir, home, other, target) {
		t.Fatal("creation record traveled to an unrelated project")
	}
	if OwnWorkbenchWriteOK(supportDir, home, base, filepath.Join(base, "fixture.txt")) {
		t.Fatal("workbench record authorized a write in the base checkout")
	}
	if OwnWorkbenchWriteOK(supportDir, home, base, filepath.Join(bench, ".git")) {
		t.Fatal("workbench record authorized changing its own Git link")
	}
}

func TestOwnWorkbenchWriteRechecksIdentityAndTarget(t *testing.T) {
	supportDir, home, base, bench := ownFixture(t)
	if err := RecordOwnWorkbench(supportDir, home, base, bench); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(bench, "fixture.txt")
	if err := os.WriteFile(target, []byte("ordinary file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !OwnWorkbenchWriteOK(supportDir, home, base, target) {
		t.Fatal("ordinary existing file did not validate")
	}
	alias := filepath.Join(bench, "alias.txt")
	if err := os.Link(target, alias); err != nil {
		t.Fatal(err)
	}
	if OwnWorkbenchWriteOK(supportDir, home, base, target) {
		t.Fatal("a multiply linked file gained the write exemption")
	}
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	realDir := filepath.Join(bench, "real")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(bench, "redirected")
	if err := os.Symlink(realDir, symlink); err != nil {
		t.Fatal(err)
	}
	if OwnWorkbenchWriteOK(supportDir, home, base, filepath.Join(symlink, "fixture.txt")) {
		t.Fatal("a symbolic directory was accepted as a target ancestor")
	}
	record, ok := readOwnRecord(filepath.Join(supportDir, "projects"), bench)
	if !ok {
		t.Fatal("valid proof could not be read")
	}
	if err := os.Rename(filepath.Join(record.Metadata, "gitdir"), filepath.Join(record.Metadata, "gitdir.saved")); err != nil {
		t.Fatal(err)
	}
	if OwnWorkbenchWriteOK(supportDir, home, base, target) {
		t.Fatal("the proof was accepted after its reverse link was lost")
	}
}

// Captured 2026-12-09: 245 of the last 300 approval cards were approval:wipe
// for writes inside a lane's own slot, because the slot predated provenance
// records (support dir held zero) and pool slots are reused, never recreated.
func TestBackfillRecordsPreexistingSlotsOnly(t *testing.T) {
	supportDir, home, base, bench := ownFixture(t)
	target := filepath.Join(bench, "fixture.txt")
	if OwnWorkbenchWriteOK(supportDir, home, base, target) {
		t.Fatal("precondition: a slot with no record must not be accepted")
	}
	benches := []State{{Agent: "worker", Dir: bench}, {Agent: "gone", Dir: filepath.Join(filepath.Dir(bench), "gone"), Missing: true}}
	if n := BackfillOwnWorkbenches(supportDir, home, base, benches); n != 1 {
		t.Fatalf("backfill wrote %d records, want 1", n)
	}
	if !OwnWorkbenchWriteOK(supportDir, home, base, target) {
		t.Fatal("backfilled slot still not accepted")
	}
	if n := BackfillOwnWorkbenches(supportDir, home, base, benches); n != 0 {
		t.Fatalf("second backfill rewrote %d current records, want 0", n)
	}
	// A directory that merely sits in worktrees/ with no Git linkage gains nothing.
	fake := filepath.Join(filepath.Dir(bench), "fake")
	if err := os.Mkdir(fake, 0o700); err != nil {
		t.Fatal(err)
	}
	if n := BackfillOwnWorkbenches(supportDir, home, base, []State{{Agent: "fake", Dir: fake}}); n != 0 {
		t.Fatalf("backfill recorded an unlinked directory (%d)", n)
	}
	if OwnWorkbenchWriteOK(supportDir, home, base, filepath.Join(fake, "x")) {
		t.Fatal("unlinked directory accepted")
	}
}
