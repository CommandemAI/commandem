package journal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func installSyntheticRoots(t *testing.T, set protectedRootSet) {
	t.Helper()
	oldRoots, oldKnown := protectedJournalRoots, protectedNativeHomeKnown
	protectedJournalRoots, protectedNativeHomeKnown = set.Roots, set.NativeKnown
	t.Cleanup(func() { protectedJournalRoots, protectedNativeHomeKnown = oldRoots, oldKnown })
}
func TestAuditTempStartupHomeCannotHideNativeAccountOverride(t *testing.T) {
	j := fixture(t)
	owned := t.TempDir()
	startup := filepath.Join(owned, "harness-home")
	native := filepath.Join(owned, "native-account-home")
	calls := 0
	set := collectProtectedJournalRoots(startup, func() (string, error) { calls++; return native, nil }, "darwin", "", "")
	if calls != 1 || !set.NativeKnown {
		t.Fatal("native resolver was not admitted exactly once")
	}
	installSyntheticRoots(t, set)
	j.Dir = filepath.Join(native, "Library", "Application Support", "commandem", "journal")
	t.Setenv("HOME", startup)
	t.Setenv("COMMANDEM_HOME", filepath.Dir(j.Dir))
	t.Setenv("COMMANDEM_SNAPSHOT", "1")
	ops := j.fs()
	ops.guard = func(string) error { return nil }
	ops.isDefault = protectedDefaultDir
	ops.mkdirAll = func(string, os.FileMode) error { t.Fatal("missing native-home guard reached filesystem"); return nil }
	j.ops = &ops
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrTestOrigin) {
		t.Errorf("temp startup HOME escaped native account protection: %v", err)
	}
}
func TestAuditNativeAndStartupRootsBothProtectedButThirdRootIsolated(t *testing.T) {
	j := fixture(t)
	owned := t.TempDir()
	startup := filepath.Join(owned, "startup")
	native := filepath.Join(owned, "native")
	installSyntheticRoots(t, collectProtectedJournalRoots(startup, func() (string, error) { return native, nil }, "darwin", "", ""))
	for _, home := range []string{startup, native} {
		for _, name := range []string{"commandem", "polaris"} {
			if !protectedDefaultDir(filepath.Join(home, "Library", "Application Support", name, "journal")) {
				t.Error("one synthetic protected root missing")
			}
		}
	}
	if protectedDefaultDir(j.Dir) {
		t.Fatal("third owned isolated root falsely protected")
	}
	enableFixture(t, j)
	t.Setenv("COMMANDEM_SNAPSHOT", "1")
	ops := j.fs()
	ops.isDefault = protectedDefaultDir
	j.ops = &ops
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatalf("owned third-root harness refused: %v", err)
	}
}
func TestAuditUnknownNativeHomeRefusesHarnessBeforeFilesystem(t *testing.T) {
	j := fixture(t)
	set := collectProtectedJournalRoots(t.TempDir(), func() (string, error) { return "", errors.New("synthetic native lookup unavailable") }, "darwin", "", "")
	if set.NativeKnown {
		t.Fatal("failed native resolver was called trusted")
	}
	installSyntheticRoots(t, set)
	t.Setenv("COMMANDEM_SNAPSHOT", "1")
	ops := j.fs()
	ops.guard = func(string) error { return nil }
	ops.isDefault = protectedDefaultDir
	ops.mkdirAll = func(string, os.FileMode) error { t.Fatal("unknown native identity reached filesystem"); return nil }
	j.ops = &ops
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrTestOrigin) {
		t.Errorf("unknown native identity was treated as isolation: %v", err)
	}
}

func TestAuditUnknownNativeHomeIsNotEvidenceOfDefaultForVerify(t *testing.T) {
	j := fixture(t)
	installSyntheticRoots(t, collectProtectedJournalRoots(t.TempDir(), func() (string, error) { return "", errors.New("synthetic missing native home") }, "darwin", "", ""))
	protected, known := protectedRootStatus(j.Dir)
	if protected || known || protectedDefaultDir(j.Dir) {
		t.Fatal("unknown native identity was invented as a known default namespace")
	}
}
