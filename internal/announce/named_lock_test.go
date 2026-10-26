package announce

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func lockTargetUnchanged(t *testing.T, target string) {
	t.Helper()
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, []byte("synthetic outside lock target")) || info.Mode().Perm() != 0o640 {
		t.Errorf("NAMED_LOCK_OUTSIDE_TARGET_CHANGED: bytes_equal=%t mode=%#o", bytes.Equal(data, []byte("synthetic outside lock target")), info.Mode().Perm())
	}
}

func TestNamedNamesLockSymlinkRefusedWithoutOutsideMutation(t *testing.T) {
	dir := namedFixture(t)
	target := filepath.Join(dir, "outside-lock-target")
	if err := os.WriteFile(target, []byte("synthetic outside lock target"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "announce_names.json.lck")); err != nil {
		t.Fatal(err)
	}
	_, err := SetName(NameBinding{Name: "planner", Project: "Fixture", PreferenceKey: "Fixture", CreatedAt: namedNow()})
	if err == nil {
		t.Error("NAMED_NAMES_LOCK_SYMLINK_ADMITTED")
	}
	lockTargetUnchanged(t, target)
}

func TestNamedMailboxLockSymlinkRefusedWithoutOutsideMutation(t *testing.T) {
	dir := namedFixture(t)
	bindFixture(t, "planner")
	target := filepath.Join(dir, "outside-lock-target")
	if err := os.WriteFile(target, []byte("synthetic outside lock target"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(NamedDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(NamedDir(), ".mailbox.lck")); err != nil {
		t.Fatal(err)
	}
	_, err := StageNamed("planner", Record{ID: "blocked", Message: "synthetic private note"}, namedNow())
	if err == nil {
		t.Error("NAMED_MAILBOX_LOCK_SYMLINK_ADMITTED")
	}
	if _, err := os.Lstat(filepath.Join(NamedDir(), "blocked.json")); !os.IsNotExist(err) {
		t.Error("NAMED_MAILBOX_STAGE_CREATED_THROUGH_SYMLINK_LOCK")
	}
	lockTargetUnchanged(t, target)
}

func TestNamedRegularLockHealthyOpposite(t *testing.T) {
	dir := namedFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "announce_names.json.lck"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	bindFixture(t, "planner")
	if err := os.Mkdir(NamedDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(NamedDir(), ".mailbox.lck"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stageFixture(t, "healthy")
	records, err := ListNamed()
	if err != nil || len(records) != 1 || records[0].ID != "healthy" {
		t.Fatalf("healthy existing regular lock refused: %+v/%v", records, err)
	}
}
