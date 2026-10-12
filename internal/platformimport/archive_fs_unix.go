//go:build darwin || linux

package platformimport

import (
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// privateArchiveFS confines storage to an admitted existing directory. The
// named-path checks detect cooperating-user replacement; they do not make a
// check followed by a syscall atomic against a hostile same-UID process.
type privateArchiveFS struct {
	root     *os.Root
	path     string
	identity archiveIdentity
}

func archiveStorageError(category string) error {
	return invalid("storage_"+category, "/storage")
}

func archiveStatIdentity(info os.FileInfo) (archiveIdentity, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return archiveIdentity{}, false
	}
	identity := archiveIdentity{Device: uint64(stat.Dev), Inode: uint64(stat.Ino)}
	if !info.IsDir() {
		identity.Modified = info.ModTime().UnixNano()
	}
	return identity, true
}

func archivePrivateInfo(info os.FileInfo, directory bool, links uint64) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) {
		return archiveStorageError("ownership")
	}
	if directory != info.IsDir() || !directory && !info.Mode().IsRegular() {
		return archiveStorageError("type")
	}
	mode := os.FileMode(0o600)
	if directory {
		mode = os.ModeDir | 0o700
	} else if uint64(stat.Nlink) != links {
		return archiveStorageError("ownership")
	}
	if info.Mode() != mode {
		return archiveStorageError("mode")
	}
	return nil
}

func archiveSameInfo(before, after os.FileInfo) bool {
	a, aok := archiveStatIdentity(before)
	b, bok := archiveStatIdentity(after)
	return aok && bok && a == b && before.Mode() == after.Mode() &&
		before.Size() == after.Size() && before.ModTime().Equal(after.ModTime())
}

// archiveRootInfo admits every named ancestor before OpenRoot, which follows
// symlinks by itself. An existing .git of any type marks an excluded ancestor,
// including a linked worktree's .git file. Missing roots are never created.
func archiveRootInfo(rootPath string) (os.FileInfo, error) {
	if !filepath.IsAbs(rootPath) || filepath.Clean(rootPath) != rootPath || len(rootPath) > 4096 {
		return nil, archiveStorageError("path")
	}
	current := string(os.PathSeparator)
	parts := strings.Split(strings.TrimPrefix(rootPath, current), string(os.PathSeparator))
	if rootPath == current {
		parts = nil
	}
	var rootInfo os.FileInfo
	for index := -1; index < len(parts); index++ {
		if index >= 0 {
			current = filepath.Join(current, parts[index])
		}
		info, err := os.Lstat(current)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, archiveStorageError("root")
		}
		if _, err := os.Lstat(filepath.Join(current, ".git")); err == nil {
			return nil, archiveStorageError("git")
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, archiveStorageError("root")
		}
		rootInfo = info
	}
	if err := archivePrivateInfo(rootInfo, true, 0); err != nil {
		return nil, err
	}
	return rootInfo, nil
}

func openPrivateArchiveFS(rootPath string) (*privateArchiveFS, error) {
	named, err := archiveRootInfo(rootPath)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, archiveStorageError("root")
	}
	identity, ok := archiveStatIdentity(named)
	if !ok {
		_ = root.Close()
		return nil, archiveStorageError("identity")
	}
	fs := &privateArchiveFS{root: root, path: rootPath, identity: identity}
	if err := fs.checkRoot(); err != nil {
		_ = root.Close()
		return nil, err
	}
	return fs, nil
}

func (fs *privateArchiveFS) close() {
	if fs != nil && fs.root != nil {
		_ = fs.root.Close()
	}
}

func (fs *privateArchiveFS) checkRoot() error {
	if fs == nil || fs.root == nil {
		return archiveStorageError("root")
	}
	named, err := archiveRootInfo(fs.path)
	if err != nil {
		return err
	}
	opened, err := fs.root.Stat(".")
	if err != nil {
		return archiveStorageError("root")
	}
	if err := archivePrivateInfo(opened, true, 0); err != nil {
		return err
	}
	namedID, namedOK := archiveStatIdentity(named)
	openedID, openedOK := archiveStatIdentity(opened)
	if !namedOK || !openedOK || namedID != fs.identity || openedID != fs.identity {
		return archiveStorageError("identity")
	}
	return nil
}

func archiveStorageParts(relativePath string) ([]string, error) {
	if !relative(relativePath, false) {
		return nil, archiveStorageError("path")
	}
	parts := strings.Split(relativePath, "/")
	if len(parts) > MaxDepth {
		return nil, archiveStorageError("path")
	}
	for _, part := range parts {
		if part == ".git" {
			return nil, archiveStorageError("git")
		}
	}
	return parts, nil
}

type archiveDirectory struct {
	fs         *privateArchiveFS
	root       *os.Root
	opened     []*os.Root
	names      []string
	identities []archiveIdentity
}

func (directory *archiveDirectory) close() {
	for index := len(directory.opened) - 1; index >= 0; index-- {
		_ = directory.opened[index].Close()
	}
}

func (directory *archiveDirectory) check() error {
	if err := directory.fs.checkRoot(); err != nil {
		return err
	}
	for index, name := range directory.names {
		named, err := directory.fs.root.Lstat(name)
		if err != nil {
			return archiveStorageError("identity")
		}
		if err := archivePrivateInfo(named, true, 0); err != nil {
			return err
		}
		opened, err := directory.opened[index].Stat(".")
		if err != nil {
			return archiveStorageError("identity")
		}
		if err := archivePrivateInfo(opened, true, 0); err != nil {
			return err
		}
		namedID, namedOK := archiveStatIdentity(named)
		openedID, openedOK := archiveStatIdentity(opened)
		if !namedOK || !openedOK || namedID != directory.identities[index] || openedID != namedID {
			return archiveStorageError("identity")
		}
		if _, err := directory.opened[index].Lstat(".git"); err == nil {
			return archiveStorageError("git")
		} else if !errors.Is(err, os.ErrNotExist) {
			return archiveStorageError("read")
		}
	}
	return nil
}

// directory opens one ordinary private component at a time. Only explicit
// apply calls pass create=true; read/inspection paths never create parents.
func (fs *privateArchiveFS) directory(parts []string, create bool) (*archiveDirectory, error) {
	if err := fs.checkRoot(); err != nil {
		return nil, err
	}
	result := &archiveDirectory{fs: fs, root: fs.root}
	fail := func(err error) (*archiveDirectory, error) {
		result.close()
		return nil, err
	}
	for _, part := range parts {
		if err := result.check(); err != nil {
			return fail(err)
		}
		named, err := result.root.Lstat(part)
		if errors.Is(err, os.ErrNotExist) && create {
			if err := result.root.Mkdir(part, 0o700); err != nil {
				return fail(archiveStorageError("create"))
			}
			if err := archiveSyncDirectory(result.root); err != nil {
				return fail(err)
			}
			named, err = result.root.Lstat(part)
		}
		if errors.Is(err, os.ErrNotExist) && !create {
			if err := result.check(); err != nil {
				return fail(err)
			}
			return fail(os.ErrNotExist)
		}
		if err != nil {
			return fail(archiveStorageError("read"))
		}
		if err := archivePrivateInfo(named, true, 0); err != nil {
			return fail(err)
		}
		child, err := result.root.OpenRoot(part)
		if err != nil {
			return fail(archiveStorageError("read"))
		}
		identity, ok := archiveStatIdentity(named)
		if !ok {
			_ = child.Close()
			return fail(archiveStorageError("identity"))
		}
		name := part
		if len(result.names) > 0 {
			name = result.names[len(result.names)-1] + "/" + part
		}
		result.opened = append(result.opened, child)
		result.names = append(result.names, name)
		result.identities = append(result.identities, identity)
		result.root = child
		if err := result.check(); err != nil {
			return fail(err)
		}
	}
	return result, nil
}

func archiveSyncDirectory(root *os.Root) error {
	file, err := root.Open(".")
	if err != nil {
		return archiveStorageError("sync")
	}
	defer file.Close()
	if err := file.Sync(); err != nil {
		return archiveStorageError("sync")
	}
	return nil
}

// Root.OpenFile resolves relative symlinks even though its Unix implementation
// first uses O_NOFOLLOW. Openat on the admitted parent descriptor instead makes
// leaf no-follow an actual syscall condition; directory identity is separately
// checked by archiveDirectory before and after the operation.
func archiveOpenFile(root *os.Root, name string, flags int, mode os.FileMode) (*os.File, error) {
	parent, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	parentInfo, err := parent.Stat()
	if err != nil {
		return nil, err
	}
	if err := archivePrivateInfo(parentInfo, true, 0); err != nil {
		return nil, err
	}
	descriptorInfo, err := root.Stat(".")
	if err != nil || !os.SameFile(parentInfo, descriptorInfo) {
		return nil, archiveStorageError("identity")
	}
	fd, err := unix.Openat(int(parent.Fd()), name, flags|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, uint32(mode))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), filepath.Join(root.Name(), name)), nil
}

func (fs *privateArchiveFS) ensureDir(relativePath string) error {
	parts, err := archiveStorageParts(relativePath)
	if err != nil {
		return err
	}
	directory, err := fs.directory(parts, true)
	if err != nil {
		return err
	}
	defer directory.close()
	return directory.check()
}

func (fs *privateArchiveFS) readFile(relativePath string, limit int) ([]byte, archiveIdentity, error) {
	if limit <= 0 || limit > MaxTotalBytes {
		return nil, archiveIdentity{}, archiveStorageError("bytes")
	}
	parts, err := archiveStorageParts(relativePath)
	if err != nil {
		return nil, archiveIdentity{}, err
	}
	directory, err := fs.directory(parts[:len(parts)-1], false)
	if err != nil {
		return nil, archiveIdentity{}, err
	}
	defer directory.close()
	name := parts[len(parts)-1]
	before, err := directory.root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		if err := directory.check(); err != nil {
			return nil, archiveIdentity{}, err
		}
		return nil, archiveIdentity{}, os.ErrNotExist
	}
	if err != nil {
		return nil, archiveIdentity{}, archiveStorageError("read")
	}
	if err := archivePrivateInfo(before, false, 1); err != nil {
		return nil, archiveIdentity{}, err
	}
	if before.Size() < 0 || before.Size() > int64(limit) {
		return nil, archiveIdentity{}, archiveStorageError("bytes")
	}
	file, err := archiveOpenFile(directory.root, name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, archiveIdentity{}, archiveStorageError("read")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !archiveSameInfo(before, opened) {
		return nil, archiveIdentity{}, archiveStorageError("identity")
	}
	if err := archivePrivateInfo(opened, false, 1); err != nil {
		return nil, archiveIdentity{}, err
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return nil, archiveIdentity{}, archiveStorageError("read")
	}
	if len(data) > limit {
		return nil, archiveIdentity{}, archiveStorageError("bytes")
	}
	after, err := file.Stat()
	if err != nil || !archiveSameInfo(before, after) || after.Size() != int64(len(data)) {
		return nil, archiveIdentity{}, archiveStorageError("identity")
	}
	if err := archivePrivateInfo(after, false, 1); err != nil {
		return nil, archiveIdentity{}, err
	}
	named, err := directory.root.Lstat(name)
	if err != nil || !archiveSameInfo(after, named) {
		return nil, archiveIdentity{}, archiveStorageError("identity")
	}
	if err := archivePrivateInfo(named, false, 1); err != nil {
		return nil, archiveIdentity{}, err
	}
	if err := directory.check(); err != nil {
		return nil, archiveIdentity{}, err
	}
	identity, _ := archiveStatIdentity(after)
	return data, identity, nil
}

func (fs *privateArchiveFS) inspectFile(relativePath string, limit int) ([]byte, archiveIdentity, error) {
	return fs.readFile(relativePath, limit)
}

// createFile never replaces an occupant. A failed write leaves its private
// partial file as evidence; this layer makes no automatic rollback claim.
func (fs *privateArchiveFS) createFile(relativePath string, data []byte) (archiveIdentity, error) {
	if len(data) > MaxTotalBytes {
		return archiveIdentity{}, archiveStorageError("bytes")
	}
	parts, err := archiveStorageParts(relativePath)
	if err != nil {
		return archiveIdentity{}, err
	}
	directory, err := fs.directory(parts[:len(parts)-1], false)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = archiveStorageError("create")
		}
		return archiveIdentity{}, err
	}
	defer directory.close()
	name := parts[len(parts)-1]
	file, err := archiveOpenFile(directory.root, name, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NONBLOCK, 0o600)
	if errors.Is(err, os.ErrExist) {
		return archiveIdentity{}, archiveStorageError("collision")
	}
	if err != nil {
		return archiveIdentity{}, archiveStorageError("create")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return archiveIdentity{}, archiveStorageError("identity")
	}
	if err := archivePrivateInfo(info, false, 1); err != nil {
		return archiveIdentity{}, err
	}
	if count, err := file.Write(data); err != nil || count != len(data) {
		return archiveIdentity{}, archiveStorageError("write")
	}
	if err := file.Sync(); err != nil {
		return archiveIdentity{}, archiveStorageError("sync")
	}
	after, err := file.Stat()
	if err != nil || after.Size() != int64(len(data)) {
		return archiveIdentity{}, archiveStorageError("identity")
	}
	if err := archivePrivateInfo(after, false, 1); err != nil {
		return archiveIdentity{}, err
	}
	named, err := directory.root.Lstat(name)
	if err != nil || !archiveSameInfo(after, named) {
		return archiveIdentity{}, archiveStorageError("identity")
	}
	if err := archivePrivateInfo(named, false, 1); err != nil {
		return archiveIdentity{}, err
	}
	if err := directory.check(); err != nil {
		return archiveIdentity{}, err
	}
	if err := archiveSyncDirectory(directory.root); err != nil {
		return archiveIdentity{}, err
	}
	identity, _ := archiveStatIdentity(after)
	return identity, nil
}

// publishFile installs a durable stage by a no-replace hard link. The only
// deletion is the still-matching operation stage, after both names prove the
// same inode. A post-link error returns the expected identity to distinguish
// possibly installed state from a definitely pre-publication refusal.
func (fs *privateArchiveFS) publishFile(stage, destination string, expected archiveIdentity) (archiveIdentity, error) {
	stageParts, err := archiveStorageParts(stage)
	if err != nil {
		return archiveIdentity{}, err
	}
	destinationParts, err := archiveStorageParts(destination)
	if err != nil {
		return archiveIdentity{}, err
	}
	if stage == destination {
		return archiveIdentity{}, archiveStorageError("path")
	}
	stageDirectory, err := fs.directory(stageParts[:len(stageParts)-1], false)
	if err != nil {
		return archiveIdentity{}, archiveStorageError("publish")
	}
	defer stageDirectory.close()
	destinationDirectory, err := fs.directory(destinationParts[:len(destinationParts)-1], false)
	if err != nil {
		return archiveIdentity{}, archiveStorageError("publish")
	}
	defer destinationDirectory.close()
	stageName, destinationName := path.Base(stage), path.Base(destination)
	before, err := stageDirectory.root.Lstat(stageName)
	if err != nil {
		return archiveIdentity{}, archiveStorageError("publish")
	}
	if err := archivePrivateInfo(before, false, 1); err != nil {
		return archiveIdentity{}, err
	}
	identity, ok := archiveStatIdentity(before)
	if !ok || identity != expected {
		return archiveIdentity{}, archiveStorageError("identity")
	}
	if before.Size() < 0 || before.Size() > MaxTotalBytes {
		return archiveIdentity{}, archiveStorageError("bytes")
	}
	if _, err := destinationDirectory.root.Lstat(destinationName); err == nil {
		return archiveIdentity{}, archiveStorageError("collision")
	} else if !errors.Is(err, os.ErrNotExist) {
		return archiveIdentity{}, archiveStorageError("publish")
	}
	if err := stageDirectory.check(); err != nil {
		return archiveIdentity{}, err
	}
	if err := destinationDirectory.check(); err != nil {
		return archiveIdentity{}, err
	}
	if err := fs.root.Link(stage, destination); err != nil {
		if errors.Is(err, os.ErrExist) {
			return archiveIdentity{}, archiveStorageError("collision")
		}
		return archiveIdentity{}, archiveStorageError("publish")
	}
	stageInfo, err := stageDirectory.root.Lstat(stageName)
	if err != nil || !archiveSameInfo(before, stageInfo) {
		return identity, archiveStorageError("identity")
	}
	if err := archivePrivateInfo(stageInfo, false, 2); err != nil {
		return identity, err
	}
	destinationInfo, err := destinationDirectory.root.Lstat(destinationName)
	if err != nil || !archiveSameInfo(stageInfo, destinationInfo) {
		return identity, archiveStorageError("identity")
	}
	if err := archivePrivateInfo(destinationInfo, false, 2); err != nil {
		return identity, err
	}
	if err := stageDirectory.check(); err != nil {
		return identity, err
	}
	if err := destinationDirectory.check(); err != nil {
		return identity, err
	}
	if err := stageDirectory.root.Remove(stageName); err != nil {
		return identity, archiveStorageError("publish")
	}
	final, err := destinationDirectory.root.Lstat(destinationName)
	if err != nil || !archiveSameInfo(before, final) {
		return identity, archiveStorageError("identity")
	}
	if err := archivePrivateInfo(final, false, 1); err != nil {
		return identity, err
	}
	if err := archiveSyncDirectory(stageDirectory.root); err != nil {
		return identity, err
	}
	if err := archiveSyncDirectory(destinationDirectory.root); err != nil {
		return identity, err
	}
	if err := stageDirectory.check(); err != nil {
		return identity, err
	}
	if err := destinationDirectory.check(); err != nil {
		return identity, err
	}
	return identity, nil
}

// openLock creates or opens a validated descriptor without truncation. The
// storage owner, rather than this helper, acquires the fail-closed file lock.
func (fs *privateArchiveFS) openLock(relativePath string) (*os.File, error) {
	parts, err := archiveStorageParts(relativePath)
	if err != nil {
		return nil, err
	}
	directory, err := fs.directory(parts[:len(parts)-1], false)
	if err != nil {
		return nil, archiveStorageError("lock")
	}
	defer directory.close()
	name := parts[len(parts)-1]
	file, err := archiveOpenFile(directory.root, name, os.O_CREATE|os.O_EXCL|os.O_RDWR|syscall.O_NONBLOCK, 0o600)
	created := err == nil
	var before os.FileInfo
	if errors.Is(err, os.ErrExist) {
		before, err = directory.root.Lstat(name)
		if err != nil {
			return nil, archiveStorageError("lock")
		}
		if err := archivePrivateInfo(before, false, 1); err != nil {
			return nil, err
		}
		file, err = archiveOpenFile(directory.root, name, os.O_RDWR|syscall.O_NONBLOCK, 0)
	}
	if err != nil {
		return nil, archiveStorageError("lock")
	}
	fail := func(err error) (*os.File, error) {
		_ = file.Close()
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil || before != nil && !archiveSameInfo(before, opened) {
		return fail(archiveStorageError("identity"))
	}
	if err := archivePrivateInfo(opened, false, 1); err != nil {
		return fail(err)
	}
	named, err := directory.root.Lstat(name)
	if err != nil || !archiveSameInfo(opened, named) {
		return fail(archiveStorageError("identity"))
	}
	if err := archivePrivateInfo(named, false, 1); err != nil {
		return fail(err)
	}
	if err := directory.check(); err != nil {
		return fail(err)
	}
	if created {
		if err := file.Sync(); err != nil {
			return fail(archiveStorageError("sync"))
		}
		if err := archiveSyncDirectory(directory.root); err != nil {
			return fail(err)
		}
	}
	return file, nil
}

func (fs *privateArchiveFS) checkLock(lock *os.File) error {
	if fs == nil || lock == nil {
		return archiveStorageError("lock")
	}
	relativePath, err := filepath.Rel(fs.path, lock.Name())
	if err != nil {
		return archiveStorageError("lock")
	}
	parts, err := archiveStorageParts(filepath.ToSlash(relativePath))
	if err != nil {
		return err
	}
	directory, err := fs.directory(parts[:len(parts)-1], false)
	if err != nil {
		return archiveStorageError("lock")
	}
	defer directory.close()
	opened, err := lock.Stat()
	if err != nil {
		return archiveStorageError("lock")
	}
	if err := archivePrivateInfo(opened, false, 1); err != nil {
		return err
	}
	named, err := directory.root.Lstat(parts[len(parts)-1])
	if err != nil || !archiveSameInfo(opened, named) {
		return archiveStorageError("identity")
	}
	if err := archivePrivateInfo(named, false, 1); err != nil {
		return err
	}
	return directory.check()
}
