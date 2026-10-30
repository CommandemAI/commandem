//go:build darwin || linux

package cliupdate

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

type maintenanceFile struct {
	name     string
	file     *os.File
	identity os.FileInfo
}

type maintenanceHandle struct {
	rootPath  string
	directory *os.Root
	identity  os.FileInfo
	files     []maintenanceFile
}

func maintenancePlatformSupported() bool { return true }

func maintenanceDirectorySafe(info os.FileInfo) bool {
	if info == nil || !info.IsDir() || info.Mode().Perm() != 0700 || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return false
	}
	identity, ok := info.Sys().(*syscall.Stat_t)
	return ok && identity.Uid == uint32(os.Geteuid())
}

func maintenanceFileSafe(info os.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != 0 || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return false
	}
	identity, ok := info.Sys().(*syscall.Stat_t)
	return ok && identity.Uid == uint32(os.Geteuid()) && identity.Nlink == 1
}

func maintenanceFlockError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return ErrMaintenanceBusy
	}
	return ErrMaintenanceUnknown
}

func acquireMaintenance(root, agent string, update bool) (*maintenanceHandle, error) {
	if root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil, ErrMaintenanceUnknown
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil || physical != root {
		return nil, ErrMaintenanceUnknown
	}
	before, err := os.Lstat(root)
	if err != nil || !maintenanceDirectorySafe(before) {
		return nil, ErrMaintenanceUnknown
	}
	directory, err := os.OpenRoot(root)
	if err != nil {
		return nil, ErrMaintenanceUnknown
	}
	handle := &maintenanceHandle{rootPath: root, directory: directory, identity: before}
	fail := func(err error) (*maintenanceHandle, error) {
		if handle.close() != nil {
			return nil, ErrMaintenanceUnknown
		}
		return nil, err
	}
	opened, err := directory.Stat(".")
	if err != nil || !maintenanceDirectorySafe(opened) || !os.SameFile(before, opened) {
		return fail(ErrMaintenanceUnknown)
	}
	if update {
		if err := handle.lock("updater.lock", syscall.LOCK_EX); err != nil {
			return fail(err)
		}
	}
	kind := syscall.LOCK_SH
	if update {
		kind = syscall.LOCK_EX
	}
	if err := handle.lock("agent-"+agent+".lock", kind); err != nil {
		return fail(err)
	}
	if err := handle.check(); err != nil {
		return fail(err)
	}
	return handle, nil
}

func (handle *maintenanceHandle) lock(name string, kind int) error {
	before, err := handle.directory.Lstat(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrMaintenanceUnknown
	}
	if err == nil && !maintenanceFileSafe(before) {
		return ErrMaintenanceUnknown
	}
	flags := os.O_RDWR | syscall.O_CLOEXEC | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	var file *os.File
	if before == nil {
		// Concurrent cold launches observed ENOENT from a nonexclusive
		// O_CREATE open. Create exactly once; a competing creator is handled
		// only by reopening the now-existing leaf without any create flag.
		// All descriptor, pathname, ownership and inode checks below still apply.
		file, err = handle.directory.OpenFile(name, flags|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			file, err = handle.directory.OpenFile(name, flags, 0)
		}
	} else {
		file, err = handle.directory.OpenFile(name, flags, 0)
	}
	if err != nil {
		return ErrMaintenanceUnknown
	}
	// Retain every opened descriptor in the common cleanup path, including a
	// refusal before flock. Unlocking an unlocked descriptor is harmless.
	entry := maintenanceFile{name: name, file: file}
	handle.files = append(handle.files, entry)
	opened, err := file.Stat()
	if err != nil || !maintenanceFileSafe(opened) || (before != nil && !os.SameFile(before, opened)) {
		return ErrMaintenanceUnknown
	}
	after, err := handle.directory.Lstat(name)
	if err != nil || !maintenanceFileSafe(after) || !os.SameFile(opened, after) {
		return ErrMaintenanceUnknown
	}
	if err := maintenanceFlockError(syscall.Flock(int(file.Fd()), kind|syscall.LOCK_NB)); err != nil {
		return err
	}
	handle.files[len(handle.files)-1].identity = opened
	return nil
}

func (handle *maintenanceHandle) check() error {
	current, err := os.Lstat(handle.rootPath)
	if err != nil || !maintenanceDirectorySafe(current) || !os.SameFile(handle.identity, current) {
		return ErrMaintenanceUnknown
	}
	physical, err := filepath.EvalSymlinks(handle.rootPath)
	if err != nil || physical != handle.rootPath {
		return ErrMaintenanceUnknown
	}
	for _, entry := range handle.files {
		opened, err := entry.file.Stat()
		if err != nil || !maintenanceFileSafe(opened) || entry.identity == nil || !os.SameFile(entry.identity, opened) {
			return ErrMaintenanceUnknown
		}
		current, err := handle.directory.Lstat(entry.name)
		if err != nil || !maintenanceFileSafe(current) || !os.SameFile(opened, current) {
			return ErrMaintenanceUnknown
		}
	}
	return nil
}

func (handle *maintenanceHandle) close() error {
	failed := false
	for i := len(handle.files) - 1; i >= 0; i-- {
		file := handle.files[i].file
		if syscall.Flock(int(file.Fd()), syscall.LOCK_UN) != nil {
			failed = true
		}
		if file.Close() != nil {
			failed = true
		}
	}
	handle.files = nil
	if handle.directory != nil {
		if handle.directory.Close() != nil {
			failed = true
		}
		handle.directory = nil
	}
	if failed {
		return ErrMaintenanceUnknown
	}
	return nil
}
