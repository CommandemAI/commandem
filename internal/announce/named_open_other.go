//go:build !darwin && !linux

package announce

import "os"

func namedReadFlags() (int, bool) { return 0, false }

func namedLockFileSafe(os.FileInfo) bool { return false }

func namedDataFileSafe(os.FileInfo) bool { return false }

func namedDirectorySafe(os.FileInfo) bool { return false }
