//go:build !darwin && !linux

package brief

import "time"

// Do not use a cache where we cannot verify file ownership and mode.
func readVisibilityCache(string) (string, time.Duration) { return "", 0 }
