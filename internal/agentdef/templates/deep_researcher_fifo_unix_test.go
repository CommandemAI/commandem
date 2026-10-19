//go:build darwin || linux

package templates

import (
	"os"
	"syscall"
	"testing"
)

// Test-only explicit nonblocking admission. The fd is close-on-exec and pinned
// to the same owned FIFO. A tiny raw Write cannot fall into Go poll/retry waits.
func deepResearcherOpenOwnedFIFO(t *testing.T, path string, original os.FileInfo) *os.File {
	t.Helper()
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal("owned nonblocking FIFO release unavailable")
	}
	f := os.NewFile(uintptr(fd), "owned-fifo-release")
	if f == nil {
		_ = syscall.Close(fd)
		t.Fatal("owned FIFO release descriptor unavailable")
	}
	current, err := f.Stat()
	if err != nil || current.Mode()&os.ModeNamedPipe == 0 || !os.SameFile(original, current) {
		_ = f.Close()
		t.Fatal("owned FIFO release identity changed")
	}
	payload := []byte("owned invalid FIFO release report\n")
	if n, err := syscall.Write(fd, payload); err != nil || n != len(payload) {
		_ = f.Close()
		t.Fatal("owned nonblocking FIFO release write failed")
	}
	return f
}
