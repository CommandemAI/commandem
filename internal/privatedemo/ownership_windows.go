//go:build windows

package privatedemo

import "io/fs"

// owned has no Windows implementation. On unix, fs.FileInfo.Sys() exposes a
// POSIX syscall.Stat_t (uid + hardlink count); on Windows it exposes
// *syscall.Win32FileAttributeData instead, which carries neither a POSIX
// UID nor a hardlink count, so the same-owner / no-extra-hardlinks check
// this package depends on cannot be performed by inspecting FileInfo alone
// (it would need the Win32 security descriptor / owner SID via
// golang.org/x/sys/windows, not yet wired here).
//
// Rather than silently skip the check or approximate it, this fails closed:
// every caller (Admit/CheckTree/CheckBrake) treats an unowned file as a
// refusal, so on Windows the private-demo admission gate simply never
// admits instead of guessing at an ownership fact it cannot verify.
func owned(fs.FileInfo) bool { return false }
