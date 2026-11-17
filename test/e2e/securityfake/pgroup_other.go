//go:build !darwin && !linux

package main

import "errors"

// processGroup is unsupported here: the cleanup ledger needs POSIX process
// groups, so a requested FAKE_PIDS registration fails by name instead of
// pretending to register.
func processGroup() (int, error) {
	return 0, errors.New("process-group registration is unsupported on this platform")
}
