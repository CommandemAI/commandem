//go:build !darwin && !linux

package support

// Never fall back to a symlink-following or potentially blocking settings read.
// This inert inspection result is unavailable; existing privacy policy remains.
func privacyOverrideOpenFlags() (int, bool) { return 0, false }
