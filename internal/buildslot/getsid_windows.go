//go:build windows

package buildslot

func groupAndSession() (pgid, sid int) { return 0, 0 }

// pidExists is conservative off Unix: a recorded waiter is assumed alive.
func pidExists(int) bool { return true }
