//go:build !darwin && !linux

package claude

import "os"

func claudeHistoryPageIdentity(os.FileInfo) (historyPageFileIdentity, error) {
	return historyPageFileIdentity{}, historyPageFailure("unsupported_identity", "source file identity unavailable on this platform")
}
