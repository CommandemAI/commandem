package chatarchive

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/support"
)

const keyName = "cursor-key-v1"

func secureInfo(info os.FileInfo, permission os.FileMode, regular bool) bool {
	return info != nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().Perm() == permission && owned(info) && (!regular || info.Mode().IsRegular())
}
func sameRoot(root *os.Root, path string) bool {
	expected, e := os.Lstat(path)
	if e != nil || !expected.IsDir() || !secureInfo(expected, 0o700, false) {
		return false
	}
	actual, e := root.Stat(".")
	return e == nil && os.SameFile(expected, actual)
}
func readKey(root *os.Root) (key [32]byte, exists bool, err error) {
	before, e := root.Lstat(keyName)
	if errors.Is(e, os.ErrNotExist) {
		return key, false, nil
	}
	if e != nil || !secureInfo(before, 0o600, true) || before.Size() != 32 {
		return key, true, fail("key_unavailable")
	}
	file, e := root.OpenFile(keyName, os.O_RDONLY|noFollowFlags(), 0)
	if e != nil {
		return key, true, fail("key_unavailable")
	}
	defer file.Close()
	actual, e := file.Stat()
	if e != nil || !os.SameFile(before, actual) {
		return key, true, fail("key_unavailable")
	}
	var extra [33]byte
	n, e := io.ReadFull(file, extra[:])
	if n != 32 || e != io.ErrUnexpectedEOF {
		return key, true, fail("key_unavailable")
	}
	after, e := root.Lstat(keyName)
	if e != nil || !secureInfo(after, 0o600, true) || !os.SameFile(before, after) {
		return key, true, fail("key_unavailable")
	}
	copy(key[:], extra[:32])
	return key, true, nil
}
func (r *Reader) installationKey(create bool) (key [32]byte, err error) {
	if err = support.GuardTestWrite(r.stateDir); err != nil {
		return key, fail("key_unavailable")
	}
	// The trusted support parent must already exist. Only this purpose directory
	// may be created; never MkdirAll/chmod a caller-selected ancestor chain.
	before, e := os.Lstat(r.stateDir)
	if errors.Is(e, os.ErrNotExist) {
		if !create {
			return key, fail("invalid_cursor")
		}
		parent := filepath.Dir(r.stateDir)
		canonical, canonicalErr := filepath.EvalSymlinks(parent)
		if canonicalErr != nil || canonical != parent {
			return key, fail("key_unavailable")
		}
		if e = os.Mkdir(r.stateDir, 0o700); e != nil && !errors.Is(e, os.ErrExist) {
			return key, fail("key_unavailable")
		}
		before, e = os.Lstat(r.stateDir)
	}
	if e != nil || !before.IsDir() || !secureInfo(before, 0o700, false) {
		return key, fail("key_unavailable")
	}
	root, e := os.OpenRoot(r.stateDir)
	if e != nil {
		return key, fail("key_unavailable")
	}
	defer root.Close()
	if !sameRoot(root, r.stateDir) {
		return key, fail("key_unavailable")
	}
	key, exists, e := readKey(root)
	if e != nil {
		return key, e
	}
	if exists {
		if !sameRoot(root, r.stateDir) {
			return key, fail("key_unavailable")
		}
		return key, nil
	}
	if !create {
		return key, fail("invalid_cursor")
	}
	const lockName = "cursor-key-v1.lck"
	lockInfo, e := root.Lstat(lockName)
	flag := os.O_RDWR | noFollowFlags()
	if errors.Is(e, os.ErrNotExist) {
		flag |= os.O_CREATE | os.O_EXCL
	} else if e != nil || !secureInfo(lockInfo, 0o600, true) {
		return key, fail("key_unavailable")
	}
	lock, e := root.OpenFile(lockName, flag, 0o600)
	if errors.Is(e, os.ErrExist) {
		return key, fail("key_busy")
	}
	if e != nil {
		return key, fail("key_unavailable")
	}
	defer lock.Close()
	actual, e := lock.Stat()
	pathInfo, pe := root.Lstat(lockName)
	if e != nil || pe != nil || !secureInfo(actual, 0o600, true) || !secureInfo(pathInfo, 0o600, true) || !os.SameFile(actual, pathInfo) {
		return key, fail("key_unavailable")
	}
	if lockInfo != nil && !os.SameFile(lockInfo, actual) {
		return key, fail("key_unavailable")
	}
	ok, e := filelock.TryLock(lock)
	if e != nil {
		return key, fail("key_unavailable")
	}
	if !ok {
		return key, fail("key_busy")
	}
	defer filelock.Unlock(lock)
	if !sameRoot(root, r.stateDir) {
		return key, fail("key_unavailable")
	}
	key, exists, e = readKey(root)
	if e != nil {
		return key, e
	}
	if exists {
		if !sameRoot(root, r.stateDir) {
			return key, fail("key_unavailable")
		}
		return key, nil
	}
	if _, e = io.ReadFull(rand.Reader, key[:]); e != nil {
		return key, fail("key_unavailable")
	}
	var suffix [12]byte
	if _, e = io.ReadFull(rand.Reader, suffix[:]); e != nil {
		return key, fail("key_unavailable")
	}
	name := ".cursor-key-" + hex.EncodeToString(suffix[:])
	temporary, e := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR|noFollowFlags(), 0o600)
	if e != nil {
		return key, fail("key_unavailable")
	}
	info, e := temporary.Stat()
	if e != nil {
		temporary.Close()
		return key, fail("key_unavailable")
	}
	defer func() {
		now, se := root.Lstat(name)
		if se == nil && os.SameFile(info, now) {
			_ = root.Remove(name)
		}
	}()
	n, e := temporary.Write(key[:])
	if e != nil || n != len(key) {
		temporary.Close()
		return key, fail("key_unavailable")
	}
	if e = temporary.Sync(); e != nil {
		temporary.Close()
		return key, fail("key_unavailable")
	}
	if e = temporary.Close(); e != nil {
		return key, fail("key_unavailable")
	}
	now, e := root.Lstat(name)
	if e != nil || !secureInfo(now, 0o600, true) || !os.SameFile(info, now) || !sameRoot(root, r.stateDir) {
		return key, fail("key_unavailable")
	}
	// Atomic no-overwrite publication. Existing/corrupt winners are never
	// replaced, including an uncoordinated concurrent creator.
	if e = root.Link(name, keyName); e != nil {
		if errors.Is(e, os.ErrExist) {
			winner, exists, e := readKey(root)
			if e == nil && exists {
				return winner, nil
			}
		}
		return key, fail("key_unavailable")
	}
	directory, e := root.Open(".")
	if e != nil {
		return key, fail("key_unavailable")
	}
	e = directory.Sync()
	directory.Close()
	if e != nil || !sameRoot(root, r.stateDir) {
		return key, fail("key_unavailable")
	}
	winner, exists, e := readKey(root)
	if e != nil || !exists {
		return key, fail("key_unavailable")
	}
	return winner, nil
}
