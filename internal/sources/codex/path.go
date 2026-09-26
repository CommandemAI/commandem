package codex

import (
	"os"
	"path/filepath"
)

// sameWorkingDir compares project paths by filesystem identity after the cheap
// lexical check. Codex records the spelling of the cwd it was launched from,
// while the registry can hold another valid spelling of that directory (for
// example, a case-only alias on the default macOS filesystem or a symlink).
// os.SameFile accepts those aliases without treating distinct directories as
// equal on case-sensitive filesystems.
func sameWorkingDir(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if a == b {
		return true
	}
	aInfo, aErr := os.Stat(a)
	bInfo, bErr := os.Stat(b)
	return aErr == nil && bErr == nil && os.SameFile(aInfo, bInfo)
}
