//go:build darwin || linux

package platformimport

import (
	"os"
	"syscall"
)

// openInspectionLock opens only the existing fixed importer lock. A missing
// lock cannot synchronize a read with a writer that subsequently creates it.
// No creation/truncation flags, lock-content reads or Sync calls are permitted.
func (fs *privateArchiveFS) openInspectionLock() (*os.File, error) {
	if fs == nil || fs.root == nil {
		return nil, archiveStorageError("lock")
	}
	directory, err := fs.directory(nil, false)
	if err != nil {
		return nil, err
	}
	defer directory.close()
	before, err := directory.root.Lstat(archiveLockName)
	if err != nil {
		return nil, archiveStorageError("lock")
	}
	if err := archivePrivateInfo(before, false, 1); err != nil {
		return nil, err
	}
	file, err := archiveOpenFile(directory.root, archiveLockName, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, archiveStorageError("lock")
	}
	fail := func(err error) (*os.File, error) {
		_ = file.Close()
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil || !archiveSameInfo(before, opened) {
		return fail(archiveStorageError("identity"))
	}
	if err := archivePrivateInfo(opened, false, 1); err != nil {
		return fail(err)
	}
	named, err := directory.root.Lstat(archiveLockName)
	if err != nil || !archiveSameInfo(opened, named) {
		return fail(archiveStorageError("identity"))
	}
	if err := archivePrivateInfo(named, false, 1); err != nil {
		return fail(err)
	}
	if err := directory.check(); err != nil {
		return fail(err)
	}
	return file, nil
}
