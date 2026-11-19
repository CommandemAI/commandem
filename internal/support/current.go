package support

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// CurrentDir resolves the current support location lexically, without probing
// or migrating the filesystem. Finite recovery workers need to capture their
// authority before crossing the process boundary; even a legacy stat belongs
// inside that worker, not on the chat event's critical path. Unlike
// InspectionPath, this deliberately never falls back to a legacy directory.
func CurrentDir() string {
	if root := homeOverride(); root != "" {
		return guardTestResolvedPath(root)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	switch runtime.GOOS {
	case "darwin":
		return guardTestResolvedPath(filepath.Join(home, "Library", "Application Support", dirName))
	case "windows":
		if h := testHomeOverride(); h != "" {
			return guardTestResolvedPath(filepath.Join(h, ".local", "share", dirName))
		}
		return guardTestResolvedPath(windowsStateDir(home, os.Getenv("LOCALAPPDATA")))
	default:
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			return guardTestResolvedPath(filepath.Join(xdg, dirName))
		}
		return guardTestResolvedPath(filepath.Join(home, ".local", "share", dirName))
	}
}
