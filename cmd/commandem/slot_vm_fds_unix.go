//go:build unix

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// Verify the borrowed descriptors before wrapping them. A process such as
// Git can retain the slot environment while closing all nonstandard fds.
func inheritedSlotVMFiles() []*os.File {
	for i, mode := range [...]uint32{unix.S_IFREG, unix.S_IFIFO, unix.S_IFIFO} {
		var stat unix.Stat_t
		if err := unix.Fstat(3+i, &stat); err != nil || uint32(stat.Mode)&unix.S_IFMT != mode {
			return nil
		}
	}
	return []*os.File{os.NewFile(3, "slot-lock"), os.NewFile(4, "slot-requests"), os.NewFile(5, "slot-replies")}
}
