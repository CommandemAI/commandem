//go:build !darwin && !linux

package privacyrecovery

import "os"

func storeSupported() bool                   { return false }
func storeOpenRoot(string) (*os.File, error) { return nil, ErrStoreUnsupported }
func storeOpenAt(*os.File, string, int, os.FileMode) (*os.File, error) {
	return nil, ErrStoreUnsupported
}
func storeOpenDirAt(*os.File, string) (*os.File, error) { return nil, ErrStoreUnsupported }
func storeMkdirAt(*os.File, string) error               { return ErrStoreUnsupported }
func storeUnlinkAt(*os.File, string) error              { return ErrStoreUnsupported }
func storeRenameAt(*os.File, string, string) error      { return ErrStoreUnsupported }
func storeTryLock(*os.File) error                       { return ErrStoreUnsupported }
func storeUnlock(*os.File) error                        { return ErrStoreUnsupported }
func storePrivateRegular(os.FileInfo) bool              { return false }
func storePrivateDirectory(os.FileInfo) bool            { return false }

func storeSupportDirectory(os.FileInfo) bool { return false }
