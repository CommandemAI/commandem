//go:build darwin || linux

package cliupdate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareMaintenanceRootCreatesOnlyPrivateDedicatedLeaf(t *testing.T) {
	base := t.TempDir()
	if err := os.Chmod(base, 0755); err != nil {
		t.Fatal(err)
	}
	root, err := PrepareMaintenanceRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(root)
	if err != nil || !maintenanceDirectorySafe(info) {
		t.Fatalf("unsafe leaf: %v", err)
	}
	physical, err := filepath.EvalSymlinks(base)
	if err != nil || root != filepath.Join(physical, maintenanceDirectory) {
		t.Fatal("nonphysical namespace")
	}
	parent, err := os.Stat(base)
	if err != nil || parent.Mode().Perm() != 0755 {
		t.Fatal("existing base permissions changed")
	}
	again, err := PrepareMaintenanceRoot(base)
	if err != nil || again != root {
		t.Fatalf("not idempotent: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal("preparation created lock files or other state")
	}
}

func TestPrepareMaintenanceRootRefusesUnsafeExistingPaths(t *testing.T) {
	for _, kind := range []string{"symlink-leaf", "public-leaf", "file-leaf", "symlink-base"} {
		t.Run(kind, func(t *testing.T) {
			base := t.TempDir()
			leaf := filepath.Join(base, maintenanceDirectory)
			switch kind {
			case "symlink-leaf":
				if err := os.Symlink(t.TempDir(), leaf); err != nil {
					t.Fatal(err)
				}
			case "public-leaf":
				if err := os.Mkdir(leaf, 0755); err != nil {
					t.Fatal(err)
				}
			case "file-leaf":
				if err := os.WriteFile(leaf, []byte("unchanged"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink-base":
				alias := filepath.Join(t.TempDir(), "base")
				if err := os.Symlink(base, alias); err != nil {
					t.Fatal(err)
				}
				base = alias
			}
			if root, err := PrepareMaintenanceRoot(base); root != "" || !errors.Is(err, ErrMaintenanceUnknown) {
				t.Fatalf("unsafe path accepted %q/%v", root, err)
			}
			if kind == "public-leaf" {
				info, _ := os.Stat(leaf)
				if info.Mode().Perm() != 0755 {
					t.Fatal("unsafe leaf repaired")
				}
			}
			if kind == "file-leaf" {
				data, _ := os.ReadFile(leaf)
				if string(data) != "unchanged" {
					t.Fatal("existing file changed")
				}
			}
		})
	}
	for _, base := range []string{"", "relative", string(filepath.Separator)} {
		if _, err := PrepareMaintenanceRoot(base); !errors.Is(err, ErrMaintenanceUnknown) {
			t.Fatal("invalid base admitted")
		}
	}
}

func TestBeginAgentUseSharesUpdaterNamespaceAndUnmanagedDoesNoIO(t *testing.T) {
	base := t.TempDir()
	t.Setenv("COMMANDEM_HOME", base)
	for _, name := range []string{"local", "api:fixture", "acp:fixture", "fake-fixture"} {
		release, err := BeginAgentUse(name)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	if _, err := os.Lstat(filepath.Join(base, maintenanceDirectory)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unmanaged adapter created state")
	}
	if _, err := BeginAgentUse("Codex"); !errors.Is(err, ErrMaintenanceUnknown) {
		t.Fatal("wrong-case registered identity accepted")
	}
	root, err := PrepareMaintenanceRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	update, err := AcquireUpdate(root, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if release, err := BeginAgentUse("codex"); release != nil || !errors.Is(err, ErrMaintenanceBusy) {
		t.Fatal("launch bypassed actual update lease")
	}
	if err := update.Close(); err != nil {
		t.Fatal(err)
	}
	release, err := BeginAgentUse("codex")
	if err != nil {
		t.Fatal(err)
	}
	if lease, err := AcquireUpdate(root, "codex"); lease != nil || !errors.Is(err, ErrMaintenanceBusy) {
		t.Fatal("updater bypassed actual launch lease")
	}
	release()
	release()
	lease, err := AcquireUpdate(root, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBeginAgentUseUnsupportedUpdaterPreservesLaunchWithoutSupportIO(t *testing.T) {
	base := filepath.Join(t.TempDir(), "must-not-be-created")
	t.Setenv("COMMANDEM_HOME", base)
	starts := 0
	release, err := beginAgentUseOnPlatform("codex", false)
	if err != nil || release == nil {
		t.Fatal("unsupported updater disabled existing CLI launch")
	}
	starts++ // Owned fake continuation: no vendor process is started.
	release()
	release()
	if starts != 1 {
		t.Fatal("existing launch continuation did not run exactly once")
	}
	if _, err := os.Lstat(base); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unsupported updater launch bypass touched support state")
	}
	if release, err := beginAgentUseOnPlatform("Codex", false); release != nil || !errors.Is(err, ErrMaintenanceUnknown) {
		t.Fatal("unsupported bypass skipped canonical identity validation")
	}
}

func TestBeginAgentUseSupportedUpdaterStillBlocksFakeContinuation(t *testing.T) {
	base := t.TempDir()
	t.Setenv("COMMANDEM_HOME", base)
	root, err := PrepareMaintenanceRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	update, err := AcquireUpdate(root, "codex")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = update.Close() })
	starts := 0
	runFake := func() error {
		release, err := beginAgentUseOnPlatform("codex", true)
		if err != nil {
			return err
		}
		defer release()
		starts++
		return nil
	}
	if err := runFake(); !errors.Is(err, ErrMaintenanceBusy) || starts != 0 {
		t.Fatal("supported backend bypassed held updater or ran continuation")
	}
	if err := update.Close(); err != nil {
		t.Fatal(err)
	}
	if err := runFake(); err != nil || starts != 1 {
		t.Fatal("supported backend did not permit continuation after release")
	}
}
