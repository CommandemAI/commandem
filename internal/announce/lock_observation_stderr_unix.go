//go:build darwin || linux

package announce

import (
	"io"
	"os"
	"syscall"
)

// The optional diagnostic must not invoke os.File.Write's fd1/fd2 EPIPE
// handling: that path can terminate the caller with SIGPIPE after publication.
// One raw descriptor write leaves an output failure as an ordinary error.
// No process-global signal disposition is changed and no retry is added.
type mailboxLockStderrWriter struct{}

func (mailboxLockStderrWriter) Write(data []byte) (int, error) {
	n, err := syscall.Write(int(os.Stderr.Fd()), data)
	if n < 0 {
		n = 0
	}
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	return n, err
}
