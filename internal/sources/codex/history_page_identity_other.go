//go:build !darwin && !linux

package codex

import "os"

func historyPageIdentity(os.FileInfo) (pageFileIdentity, error) {
	return pageFileIdentity{}, pageError("unsupported_identity", "source file identity unavailable on this platform")
}
