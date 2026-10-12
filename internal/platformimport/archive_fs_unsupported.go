//go:build !darwin && !linux

package platformimport

import "os"

// No filesystem certification is claimed outside the qualified Unix platforms.
type privateArchiveFS struct {
	root     *os.Root
	path     string
	identity archiveIdentity
}

func archiveStorageError(category string) error {
	return invalid("storage_"+category, "/storage")
}

func openPrivateArchiveFS(string) (*privateArchiveFS, error) {
	return nil, archiveStorageError("platform")
}

func (*privateArchiveFS) close() {}

func (*privateArchiveFS) checkRoot() error { return archiveStorageError("platform") }

func (*privateArchiveFS) ensureDir(string) error { return archiveStorageError("platform") }

func (*privateArchiveFS) readFile(string, int) ([]byte, archiveIdentity, error) {
	return nil, archiveIdentity{}, archiveStorageError("platform")
}

func (*privateArchiveFS) inspectFile(string, int) ([]byte, archiveIdentity, error) {
	return nil, archiveIdentity{}, archiveStorageError("platform")
}

func (*privateArchiveFS) createFile(string, []byte) (archiveIdentity, error) {
	return archiveIdentity{}, archiveStorageError("platform")
}

func (*privateArchiveFS) publishFile(string, string, archiveIdentity) (archiveIdentity, error) {
	return archiveIdentity{}, archiveStorageError("platform")
}

func (*privateArchiveFS) openLock(string) (*os.File, error) {
	return nil, archiveStorageError("platform")
}

func (*privateArchiveFS) checkLock(*os.File) error { return archiveStorageError("platform") }
