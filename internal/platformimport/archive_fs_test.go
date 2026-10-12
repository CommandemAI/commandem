//go:build darwin || linux

package platformimport

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

func archiveFSRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

func archiveFSFixture(t *testing.T) *privateArchiveFS {
	t.Helper()
	filesystem, err := openPrivateArchiveFS(archiveFSRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(filesystem.close)
	return filesystem
}

func archiveFSWrite(t *testing.T, filename string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filename, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filename, mode); err != nil {
		t.Fatal(err)
	}
}

func archiveFSTree(t *testing.T, root string) map[string]struct {
	Mode os.FileMode
	Data string
} {
	t.Helper()
	result := make(map[string]struct {
		Mode os.FileMode
		Data string
	})
	if err := filepath.WalkDir(root, func(filename string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, filename)
		if err != nil {
			return err
		}
		value := struct {
			Mode os.FileMode
			Data string
		}{Mode: info.Mode()}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(filename)
			if err != nil {
				return err
			}
			value.Data = string(data)
		} else if info.Mode()&os.ModeSymlink != 0 {
			value.Data, err = os.Readlink(filename)
			if err != nil {
				return err
			}
		}
		result[relative] = value
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func expectArchiveFSError(t *testing.T, err error, category string) {
	t.Helper()
	var refusal *ValidationError
	if !errors.As(err, &refusal) || refusal.Code != "storage_"+category || refusal.Field != "/storage" {
		t.Fatalf("expected storage_%s at /storage, got %v", category, err)
	}
}

func TestPrivateArchiveFSObservationWritesNothing(t *testing.T) {
	root := archiveFSRoot(t)
	archiveFSWrite(t, filepath.Join(root, "original.json"), []byte("synthetic private original"), 0o600)
	before := archiveFSTree(t, root)
	filesystem, err := openPrivateArchiveFS(root)
	if err != nil {
		t.Fatal(err)
	}
	defer filesystem.close()
	for _, read := range []func(string, int) ([]byte, archiveIdentity, error){filesystem.readFile, filesystem.inspectFile} {
		if _, _, err := read("missing/selected/archive.json", 128); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("missing selected destination did not remain absent: %v", err)
		}
		data, identity, err := read("original.json", 128)
		if err != nil || string(data) != "synthetic private original" || identity.Inode == 0 || identity.Modified == 0 {
			t.Fatalf("actual bounded observation failed: %v", err)
		}
	}
	if !reflect.DeepEqual(before, archiveFSTree(t, root)) {
		t.Fatal("construction or observation changed the synthetic storage tree")
	}
	missing := filepath.Join(root, "absent-root")
	_, err = openPrivateArchiveFS(missing)
	expectArchiveFSError(t, err, "root")
	if !reflect.DeepEqual(before, archiveFSTree(t, root)) {
		t.Fatal("missing-root refusal created storage state")
	}
	t.Log("delivery: canonical existing root and actual missing/present reads completed with identical names, modes and bytes; missing-root constructor created nothing")
}

func TestPrivateArchiveFSRootAdmission(t *testing.T) {
	for _, test := range []struct {
		name     string
		category string
		prepare  func(*testing.T, string) string
	}{
		{"relative", "path", func(_ *testing.T, _ string) string { return "relative-private-root" }},
		{"unclean", "path", func(_ *testing.T, root string) string { return root + "/." }},
		{"unsafe_mode", "mode", func(t *testing.T, root string) string {
			if err := os.Chmod(root, 0o755); err != nil {
				t.Fatal(err)
			}
			return root
		}},
		{"root_symlink", "root", func(t *testing.T, root string) string {
			link := root + "-symlink"
			if err := os.Symlink(root, link); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Remove(link) })
			return link
		}},
		{"ancestor_symlink", "root", func(t *testing.T, root string) string {
			child := filepath.Join(root, "child")
			if err := os.Mkdir(child, 0o700); err != nil {
				t.Fatal(err)
			}
			link := root + "-ancestor"
			if err := os.Symlink(root, link); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Remove(link) })
			return filepath.Join(link, "child")
		}},
		{"git_directory", "git", func(t *testing.T, root string) string {
			if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
				t.Fatal(err)
			}
			return root
		}},
		{"worktree_git_file", "git", func(t *testing.T, root string) string {
			archiveFSWrite(t, filepath.Join(root, ".git"), []byte("gitdir: synthetic-only"), 0o600)
			child := filepath.Join(root, "private")
			if err := os.Mkdir(child, 0o700); err != nil {
				t.Fatal(err)
			}
			return child
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := archiveFSRoot(t)
			selected := test.prepare(t, root)
			before := archiveFSTree(t, root)
			_, err := openPrivateArchiveFS(selected)
			expectArchiveFSError(t, err, test.category)
			if !reflect.DeepEqual(before, archiveFSTree(t, root)) {
				t.Fatal("root admission refusal changed synthetic original state")
			}
		})
	}
	t.Log("delivery: malformed root, unsafe permissions, root/ancestor aliases, Git directory and worktree Git-file ancestry reached actual constructor and refused without writes")
}

func TestPrivateArchiveFSRootReplacement(t *testing.T) {
	filesystem := archiveFSFixture(t)
	archiveFSWrite(t, filepath.Join(filesystem.path, "original.json"), []byte("preserved original"), 0o600)
	moved := filesystem.path + "-moved"
	if err := os.Rename(filesystem.path, moved); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(moved) })
	if err := os.Mkdir(filesystem.path, 0o700); err != nil {
		t.Fatal(err)
	}
	before := archiveFSTree(t, moved)
	expectArchiveFSError(t, filesystem.checkRoot(), "identity")
	expectArchiveFSError(t, filesystem.ensureDir("new/directory"), "identity")
	_, _, err := filesystem.readFile("original.json", 128)
	expectArchiveFSError(t, err, "identity")
	if !reflect.DeepEqual(before, archiveFSTree(t, moved)) || len(archiveFSTree(t, filesystem.path)) != 1 {
		t.Fatal("root replacement refusal mutated old or replacement directory")
	}
	t.Log("delivery: opened root renamed and equal-mode replacement created at selected name; descriptor/named identity check refused before mutation")
}

func TestPrivateArchiveFSPrivateCreateAndBounds(t *testing.T) {
	filesystem := archiveFSFixture(t)
	if err := filesystem.ensureDir("imports/selected"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"imports", "imports/selected"} {
		info, err := os.Lstat(filepath.Join(filesystem.path, name))
		if err != nil || info.Mode() != os.ModeDir|0o700 {
			t.Fatalf("created directory was not exactly private: %v", err)
		}
	}
	data := []byte("actual reviewed normalized bytes")
	identity, err := filesystem.createFile("imports/selected/item.json", data)
	if err != nil {
		t.Fatal(err)
	}
	actual, observed, err := filesystem.readFile("imports/selected/item.json", len(data))
	if err != nil || observed != identity || !bytes.Equal(actual, data) {
		t.Fatalf("created bytes/identity failed exact readback: %v", err)
	}
	before := archiveFSTree(t, filesystem.path)
	_, _, err = filesystem.readFile("imports/selected/item.json", len(data)-1)
	expectArchiveFSError(t, err, "bytes")
	_, _, err = filesystem.readFile("imports/selected/item.json", MaxTotalBytes+1)
	expectArchiveFSError(t, err, "bytes")
	_, err = filesystem.createFile("imports/selected/item.json", []byte("foreign replacement"))
	expectArchiveFSError(t, err, "collision")
	_, err = filesystem.createFile("imports/selected/too-large.json", make([]byte, MaxTotalBytes+1))
	expectArchiveFSError(t, err, "bytes")
	for _, name := range []string{"../outside", "/absolute", "imports/../outside", "imports\\outside", strings.Repeat("nested/", MaxDepth) + "item"} {
		expectArchiveFSError(t, filesystem.ensureDir(name), "path")
	}
	if !reflect.DeepEqual(before, archiveFSTree(t, filesystem.path)) {
		t.Fatal("bounds/path/collision refusal changed admitted bytes or created files")
	}
	t.Log("delivery: explicit 0700 parents and 0600 O_EXCL file read back exactly; independent byte/depth/path and occupied-target negatives preserved actual bytes")
}

func TestPrivateArchiveFSUnsafeOccupants(t *testing.T) {
	for _, test := range []struct {
		name     string
		category string
		prepare  func(*testing.T, *privateArchiveFS)
	}{
		{"file_mode", "mode", func(t *testing.T, f *privateArchiveFS) {
			archiveFSWrite(t, filepath.Join(f.path, "selected.json"), []byte("foreign original"), 0o644)
		}},
		{"hardlink", "ownership", func(t *testing.T, f *privateArchiveFS) {
			archiveFSWrite(t, filepath.Join(f.path, "selected.json"), []byte("foreign original"), 0o600)
			if err := os.Link(filepath.Join(f.path, "selected.json"), filepath.Join(f.path, "foreign-alias.json")); err != nil {
				t.Fatal(err)
			}
		}},
		{"leaf_symlink", "type", func(t *testing.T, f *privateArchiveFS) {
			archiveFSWrite(t, filepath.Join(f.path, "original.json"), []byte("foreign original"), 0o600)
			if err := os.Symlink("original.json", filepath.Join(f.path, "selected.json")); err != nil {
				t.Fatal(err)
			}
		}},
		{"leaf_directory", "type", func(t *testing.T, f *privateArchiveFS) {
			if err := os.Mkdir(filepath.Join(f.path, "selected.json"), 0o700); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			filesystem := archiveFSFixture(t)
			test.prepare(t, filesystem)
			before := archiveFSTree(t, filesystem.path)
			for _, read := range []func(string, int) ([]byte, archiveIdentity, error){filesystem.readFile, filesystem.inspectFile} {
				_, _, err := read("selected.json", 128)
				expectArchiveFSError(t, err, test.category)
			}
			if !reflect.DeepEqual(before, archiveFSTree(t, filesystem.path)) {
				t.Fatal("unsafe occupant observation changed foreign state")
			}
		})
	}
	for _, test := range []struct {
		name     string
		category string
		prepare  func(*testing.T, *privateArchiveFS)
	}{
		{"nested_symlink", "type", func(t *testing.T, f *privateArchiveFS) {
			if err := os.Mkdir(filepath.Join(f.path, "ordinary"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("ordinary", filepath.Join(f.path, "selected")); err != nil {
				t.Fatal(err)
			}
		}},
		{"nested_mode", "mode", func(t *testing.T, f *privateArchiveFS) {
			if err := os.Mkdir(filepath.Join(f.path, "selected"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{"nested_git", "git", func(t *testing.T, f *privateArchiveFS) {
			if err := os.Mkdir(filepath.Join(f.path, "selected"), 0o700); err != nil {
				t.Fatal(err)
			}
			archiveFSWrite(t, filepath.Join(f.path, "selected", ".git"), []byte("gitdir: synthetic"), 0o600)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			filesystem := archiveFSFixture(t)
			test.prepare(t, filesystem)
			before := archiveFSTree(t, filesystem.path)
			_, _, err := filesystem.inspectFile("selected/missing.json", 128)
			expectArchiveFSError(t, err, test.category)
			expectArchiveFSError(t, filesystem.ensureDir("selected/new"), test.category)
			if !reflect.DeepEqual(before, archiveFSTree(t, filesystem.path)) {
				t.Fatal("unsafe parent refusal changed foreign state")
			}
		})
	}
	t.Log("delivery: actual unsafe file mode, hardlink, leaf aliases/types and nested private-tree aliases/modes/Git markers refused without opening or rewriting foreign payloads")
}

func TestPrivateArchiveFSLeafNoFollowControl(t *testing.T) {
	filesystem := archiveFSFixture(t)
	archiveFSWrite(t, filepath.Join(filesystem.path, "original.json"), []byte("no-follow canary"), 0o600)
	if err := os.Symlink("original.json", filepath.Join(filesystem.path, "alias.json")); err != nil {
		t.Fatal(err)
	}
	file, err := archiveOpenFile(filesystem.root, "alias.json", os.O_RDONLY, 0)
	if err == nil {
		file.Close()
		t.Fatal("leaf syscall followed an actual within-root symlink")
	}
	t.Log("delivery: within-root leaf symlink reached actual Openat boundary and refused; omitting O_NOFOLLOW must make this assertion fail")
}

func TestPrivateArchiveFSPublish(t *testing.T) {
	filesystem := archiveFSFixture(t)
	for _, dir := range []string{"stages", "archives"} {
		if err := filesystem.ensureDir(dir); err != nil {
			t.Fatal(err)
		}
	}
	data := []byte("reviewed archive publication")
	identity, err := filesystem.createFile("stages/owned.json", data)
	if err != nil {
		t.Fatal(err)
	}
	published, err := filesystem.publishFile("stages/owned.json", "archives/selected.json", identity)
	if err != nil || published != identity {
		t.Fatalf("durable no-replace publication failed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(filesystem.path, "stages", "owned.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("successful publication retained its stage name: %v", err)
	}
	actual, observed, err := filesystem.inspectFile("archives/selected.json", 128)
	if err != nil || observed != identity || !bytes.Equal(actual, data) {
		t.Fatalf("published file not exact bytes/inode with a single remaining link: %v", err)
	}
	t.Log("delivery: verified private stage linked without replacement, both names shared expected inode, owned stage removed, final single-link private file read back exactly")
}

func TestPrivateArchiveFSPublishRefusalsPreserveForeignState(t *testing.T) {
	for _, test := range []struct {
		name     string
		category string
		prepare  func(*testing.T, *privateArchiveFS, archiveIdentity) archiveIdentity
	}{
		{"equal_bytes_foreign_destination", "collision", func(t *testing.T, f *privateArchiveFS, identity archiveIdentity) archiveIdentity {
			archiveFSWrite(t, filepath.Join(f.path, "destination.json"), []byte("same reviewed bytes"), 0o600)
			return identity
		}},
		{"wrong_stage_identity", "identity", func(_ *testing.T, _ *privateArchiveFS, identity archiveIdentity) archiveIdentity {
			identity.Inode++
			return identity
		}},
		{"stage_hardlink", "ownership", func(t *testing.T, f *privateArchiveFS, identity archiveIdentity) archiveIdentity {
			if err := os.Link(filepath.Join(f.path, "stage.json"), filepath.Join(f.path, "foreign-alias.json")); err != nil {
				t.Fatal(err)
			}
			return identity
		}},
		{"destination_symlink", "collision", func(t *testing.T, f *privateArchiveFS, identity archiveIdentity) archiveIdentity {
			archiveFSWrite(t, filepath.Join(f.path, "foreign.json"), []byte("foreign original"), 0o600)
			if err := os.Symlink("foreign.json", filepath.Join(f.path, "destination.json")); err != nil {
				t.Fatal(err)
			}
			return identity
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			filesystem := archiveFSFixture(t)
			identity, err := filesystem.createFile("stage.json", []byte("same reviewed bytes"))
			if err != nil {
				t.Fatal(err)
			}
			expected := test.prepare(t, filesystem, identity)
			before := archiveFSTree(t, filesystem.path)
			published, err := filesystem.publishFile("stage.json", "destination.json", expected)
			expectArchiveFSError(t, err, test.category)
			if published != (archiveIdentity{}) {
				t.Fatal("definite pre-link refusal reported possible publication")
			}
			if !reflect.DeepEqual(before, archiveFSTree(t, filesystem.path)) {
				t.Fatal("publication refusal changed foreign bytes or removed its owned stage")
			}
		})
	}
	t.Log("delivery: actual equal-byte foreign destination, wrong stage identity, hardlink and symlink collision reached publication and preserved all names/modes/bytes")
}

func TestPrivateArchiveFSLockDescriptors(t *testing.T) {
	filesystem := archiveFSFixture(t)
	first, err := filesystem.openLock("import.lock")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := filesystem.checkLock(first); err != nil {
		t.Fatal(err)
	}
	second, err := filesystem.openLock("import.lock")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	firstInfo, err := first.Stat()
	if err != nil {
		t.Fatal(err)
	}
	secondInfo, err := second.Stat()
	if err != nil || !os.SameFile(firstInfo, secondInfo) || firstInfo.Mode() != 0o600 {
		t.Fatalf("reopened lock lost private identity: %v", err)
	}
	locked, err := filelock.TryLock(first)
	if err != nil || !locked {
		t.Fatalf("first actual lock failed: %v", err)
	}
	defer filelock.Unlock(first)
	if locked, err := filelock.TryLock(second); err != nil || locked {
		t.Fatalf("independent lock descriptor did not contend: locked=%t err=%v", locked, err)
	}
	if err := os.Chmod(filepath.Join(filesystem.path, "import.lock"), 0o644); err != nil {
		t.Fatal(err)
	}
	expectArchiveFSError(t, filesystem.checkLock(first), "mode")
	if err := os.Chmod(filepath.Join(filesystem.path, "import.lock"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(filesystem.path, "import.lock"), filepath.Join(filesystem.path, "old.lock")); err != nil {
		t.Fatal(err)
	}
	archiveFSWrite(t, filepath.Join(filesystem.path, "import.lock"), nil, 0o600)
	expectArchiveFSError(t, filesystem.checkLock(first), "identity")
	t.Log("delivery: separate safe lock descriptors referenced one inode and contended through actual filelock; later mode/name replacement refused after acquisition")
}

func TestPrivateArchiveFSLockRefusals(t *testing.T) {
	for _, test := range []struct {
		name     string
		category string
		prepare  func(*testing.T, *privateArchiveFS)
	}{
		{"mode", "mode", func(t *testing.T, f *privateArchiveFS) {
			archiveFSWrite(t, filepath.Join(f.path, "import.lock"), []byte("original lock occupant"), 0o644)
		}},
		{"symlink", "type", func(t *testing.T, f *privateArchiveFS) {
			archiveFSWrite(t, filepath.Join(f.path, "foreign.json"), []byte("original lock occupant"), 0o600)
			if err := os.Symlink("foreign.json", filepath.Join(f.path, "import.lock")); err != nil {
				t.Fatal(err)
			}
		}},
		{"hardlink", "ownership", func(t *testing.T, f *privateArchiveFS) {
			archiveFSWrite(t, filepath.Join(f.path, "import.lock"), []byte("original lock occupant"), 0o600)
			if err := os.Link(filepath.Join(f.path, "import.lock"), filepath.Join(f.path, "foreign.json")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			filesystem := archiveFSFixture(t)
			test.prepare(t, filesystem)
			before := archiveFSTree(t, filesystem.path)
			_, err := filesystem.openLock("import.lock")
			expectArchiveFSError(t, err, test.category)
			if !reflect.DeepEqual(before, archiveFSTree(t, filesystem.path)) {
				t.Fatal("unsafe lock refusal truncated or changed its occupant")
			}
		})
	}
	filesystem := archiveFSFixture(t)
	before := archiveFSTree(t, filesystem.path)
	_, err := filesystem.openLock("missing-parent/import.lock")
	expectArchiveFSError(t, err, "lock")
	if !reflect.DeepEqual(before, archiveFSTree(t, filesystem.path)) {
		t.Fatal("lock open created implicit parent directories")
	}
	t.Log("delivery: unsafe lock mode, alias, hardlink and missing parent refused without truncation, metadata changes or implicit parent creation")
}

func TestPrivateArchiveFSFileModificationIdentity(t *testing.T) {
	filesystem := archiveFSFixture(t)
	identity, err := filesystem.createFile("selected.json", []byte("unchanged visible bytes"))
	if err != nil {
		t.Fatal(err)
	}
	changed := time.Unix(0, identity.Modified).Add(time.Second)
	if err := os.Chtimes(filepath.Join(filesystem.path, "selected.json"), changed, changed); err != nil {
		t.Fatal(err)
	}
	_, observed, err := filesystem.readFile("selected.json", 128)
	if err != nil || observed.Inode != identity.Inode || observed.Device != identity.Device || observed.Modified == identity.Modified {
		t.Fatalf("same inode with changed mtime retained its old proof identity: %v", err)
	}
	if err := filesystem.ensureDir("new-child"); err != nil {
		t.Fatal(err)
	}
	if filesystem.identity.Modified != 0 || filesystem.checkRoot() != nil {
		t.Fatal("ordinary child creation invalidated admitted directory identity")
	}
	t.Log("delivery: same bytes/inode with an explicit later mtime changed file identity; ordinary child creation retained stable directory identity, without an inode-generation claim")
}

func TestPrivateArchiveFSErrorsAreContentFree(t *testing.T) {
	filesystem := archiveFSFixture(t)
	canary := "synthetic-filename-canary"
	archiveFSWrite(t, filepath.Join(filesystem.path, canary), []byte("synthetic-body-canary"), 0o644)
	_, _, err := filesystem.readFile(canary, 128)
	expectArchiveFSError(t, err, "mode")
	for _, value := range []string{canary, "synthetic-body-canary", filesystem.path} {
		if strings.Contains(err.Error(), value) {
			t.Fatal("storage diagnostic included source or filesystem content")
		}
	}
	t.Log("delivery: actual unsafe synthetic filename/body returned fixed categorical error at /storage only")
}
