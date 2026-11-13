//go:build darwin && !osusergo

package journal

import (
	"fmt"
	"os/user"
	"path/filepath"
)

// The supported Darwin standard-library path resolves the UID through
// getpwuid_r, including CGO_ENABLED=0, and does not take HomeDir from HOME.
func trustedNativeHome() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	if u.HomeDir == "" || !filepath.IsAbs(u.HomeDir) {
		return "", fmt.Errorf("native account home is unavailable")
	}
	return filepath.Clean(u.HomeDir), nil
}
