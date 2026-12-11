//go:build windows

package agents

import "os"

// ownedByCurrentUser: Windows has no uid in its file info, so the owner check
// does not apply and never refuses.
func ownedByCurrentUser(info os.FileInfo) bool { return true }
