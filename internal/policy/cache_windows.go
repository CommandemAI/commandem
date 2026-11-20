//go:build windows

package policy

import "os"

func ownedByUs(fi os.FileInfo) bool { return true }
