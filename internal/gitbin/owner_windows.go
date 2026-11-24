//go:build windows

package gitbin

import "os"

// untrustedOwner cannot read a POSIX owner on Windows. The path checks in
// resolve (not under the support dir, not a directory) still apply; the
// candidate list is POSIX-only, so a Windows host fails closed with "no trusted
// git binary found" unless git is on PATH.
func untrustedOwner(os.FileInfo) bool { return false }
