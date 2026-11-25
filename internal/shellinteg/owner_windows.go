//go:build windows

package shellinteg

import "os"

func owned(st os.FileInfo) bool { return false }
