//go:build !darwin && !linux

package matrixlearning

import "os"

// Unsupported systems refuse capture rather than falling back to an unsafe open.
func storeSupported() bool                   { return false }
func storeOpenRoot(string) (*os.File, error) { return nil, ErrStoreUnsupported }
func storeOpenAt(*os.File, string, int, os.FileMode) (*os.File, error) {
	return nil, ErrStoreUnsupported
}
func storeOpenDirAt(*os.File, string) (*os.File, error)    { return nil, ErrStoreUnsupported }
func storeMkdirAt(*os.File, string) error                  { return ErrStoreUnsupported }
func storeLinkAt(*os.File, string, *os.File, string) error { return ErrStoreUnsupported }
func storeUnlinkAt(*os.File, string) error                 { return ErrStoreUnsupported }
func storeTryLock(*os.File) error                          { return ErrStoreUnsupported }
func storeTryReadLock(*os.File) error                      { return ErrStoreUnsupported }
func storeUnlock(*os.File) error                           { return ErrStoreUnsupported }

func storePrivateRegular(os.FileInfo) bool   { return false }
func storePrivateDirectory(os.FileInfo) bool { return false }
