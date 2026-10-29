//go:build !darwin && !linux

package announce

import "errors"

// Named stores require the Darwin/Linux nofollow and owner checks. On other
// platforms diagnostics report an internal unsupported error, which the
// optional sink ignores; no unqualified fd2 writer is used.
type mailboxLockStderrWriter struct{}

func (mailboxLockStderrWriter) Write([]byte) (int, error) {
	return 0, errors.New("announce: mailbox lock diagnostics unsupported on this platform")
}
