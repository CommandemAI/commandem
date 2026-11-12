//go:build windows

package simulation

import "os"

// This private macOS fixture has no Windows ownership admission.
func owned(os.FileInfo) bool      { return false }
func singleLink(os.FileInfo) bool { return false }
