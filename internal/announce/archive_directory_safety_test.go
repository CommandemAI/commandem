package announce

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func isolateArchiveSafety(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	for _, key := range []string{"COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"} {
		t.Setenv(key, filepath.Join(root, "support"))
	}
	return root
}

func TestArchiveRefusesDirectorySymlinkAndKeepsLiveRecord(t *testing.T) {
	root := isolateArchiveSafety(t)
	sentinel := filepath.Join(root, "sentinel")
	if err := os.Mkdir(sentinel, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sentinel, 0o750); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(sentinel, "marker")
	if err := os.WriteFile(marker, []byte("owned sentinel"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(ArchiveDir()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sentinel, ArchiveDir()); err != nil {
		t.Fatal(err)
	}
	if err := Write(Record{ID: "archive-link-fixture", Project: "fixture", Message: "owned fixture"}); err != nil {
		t.Fatal(err)
	}
	err := RemoveArchived("archive-link-fixture", ArchiveRouted)
	var refusal *ArchiveError
	if !errors.As(err, &refusal) {
		t.Errorf("archive directory symlink must return named ArchiveError, got %v", err)
	}
	if _, err := os.Stat(recordPath("archive-link-fixture")); err != nil {
		t.Errorf("refused archive must retain live record: %v", err)
	}
	info, err := os.Stat(sentinel)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o750 {
		t.Errorf("sentinel mode changed to %o", info.Mode().Perm())
	}
	entries, err := os.ReadDir(sentinel)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "marker" {
		t.Errorf("archive append escaped into sentinel: %v", entries)
	}
	content, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(content, []byte("owned sentinel")) {
		t.Error("sentinel content changed")
	}
}

func TestArchiveRefusesLeafSymlinkWithoutChangingOwnedSentinel(t *testing.T) {
	root := isolateArchiveSafety(t)
	if err := os.MkdirAll(ArchiveDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(root, "leaf-sentinel")
	original := []byte("owned leaf sentinel")
	if err := os.WriteFile(sentinel, original, 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	if err := os.Symlink(sentinel, archivePath(ArchiveStaged, now)); err != nil {
		t.Fatal(err)
	}
	err := archiveRaw(ArchiveStaged, "owned-leaf", ArchiveRouted, []byte(`{"id":"owned-leaf"}`), now)
	var refusal *ArchiveError
	if !errors.As(err, &refusal) {
		t.Errorf("archive leaf symlink must return named ArchiveError, got %v", err)
	}
	content, err := os.ReadFile(sentinel)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(content, original) {
		t.Error("archive leaf symlink changed sentinel content")
	}
}
