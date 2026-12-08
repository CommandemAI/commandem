package policy

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPinnedProjectKeepsStartupBaselineAfterTemporaryReadError(t *testing.T) {
	const rule = "synthetic-pinned-project-start"
	dir := projectDir(t, "deny = ['"+rule+"']\n")
	PinGlobal()
	t.Cleanup(UnpinGlobal)
	PinProject(dir)

	manifest := filepath.Join(dir, "commandem.toml")
	if err := os.Rename(manifest, manifest+".fixture"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(manifest, 0700); err != nil {
		t.Fatal(err)
	}
	// The fixture directory at the manifest path forces an I/O error and
	// avoids the parse-error cache. A late observer cannot replace the pin.
	PinProject(dir)
	if err := EffectiveFor(dir).ReadError(); err == nil {
		t.Fatal("an unreadable current policy was accepted")
	}
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	writeProject(t, dir, "")
	got := EffectiveFor(dir)
	if err := got.ReadError(); err != nil {
		t.Fatalf("a temporary read error poisoned the valid startup baseline: %v", err)
	}
	if !slices.Contains(got.UnattendedDenyEntries(), NormalizeEntry(rule)) {
		t.Fatal("repair discarded a startup restriction")
	}
}

func TestPinnedProjectWithUnreadableStartupNeedsNewAuthorization(t *testing.T) {
	dir := projectDir(t, "")
	manifest := filepath.Join(dir, "commandem.toml")
	if err := os.Rename(manifest, manifest+".fixture"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(manifest, 0700); err != nil {
		t.Fatal(err)
	}
	PinGlobal()
	t.Cleanup(UnpinGlobal)
	PinProject(dir)
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	writeProject(t, dir, "")
	if err := EffectiveFor(dir).ReadError(); err == nil {
		t.Fatal("repair replaced an unreadable startup snapshot without new authorization")
	}
	UnpinGlobal()
	PinGlobal()
	PinProject(dir)
	if err := EffectiveFor(dir).ReadError(); err != nil {
		t.Fatalf("fresh authorization did not read the repaired policy: %v", err)
	}
}

func TestPinProjectFromReleasesCanonicalKeyAfterWorktreeRemoval(t *testing.T) {
	primary := projectDir(t, "deny = ['synthetic-primary-keep']\n")
	realParent := t.TempDir()
	realWorktree := filepath.Join(realParent, "worktree")
	if err := os.Mkdir(realWorktree, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(realParent, alias); err != nil {
		t.Skipf("symlink alias unavailable: %v", err)
	}

	PinGlobal()
	t.Cleanup(UnpinGlobal)
	PinProject(primary)
	baseline := PinnedProjectEnvironment()
	release := PinProjectFrom(filepath.Join(alias, "worktree"), primary)
	if PinnedProjectEnvironment() == baseline {
		t.Fatal("fixture did not register a worktree through its alias")
	}
	if err := os.Remove(realWorktree); err != nil {
		t.Fatal(err)
	}
	release()
	if PinnedProjectEnvironment() != baseline {
		t.Fatal("releasing the deleted worktree through its alias left a canonical pin")
	}
}
