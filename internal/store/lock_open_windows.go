//go:build windows

package store

// openNoFollow is zero on Windows, which has no O_NOFOLLOW. The unix test
// that plants a symlink lock is skipped there.
const openNoFollow = 0
