//go:build !darwin && !linux

package platformimport

import "os"

func (*privateArchiveFS) openInspectionLock() (*os.File, error) {
	return nil, archiveStorageError("platform")
}
