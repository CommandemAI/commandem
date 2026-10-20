//go:build !darwin && !linux

package privacygate

// Do not substitute a potentially blocking or symlink-following open. Only the
// optional disk cache is unavailable; scans and in-process memoization remain.
func workspaceCacheOpenFlags() (int, bool) { return 0, false }
