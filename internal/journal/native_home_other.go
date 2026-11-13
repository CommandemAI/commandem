//go:build !darwin || osusergo

package journal

import "fmt"

// The first implementation claims a native-account anchor only on Darwin's
// getpwuid_r path. os/user's fallback may itself trust HOME. Unknown identity
// makes harness writes refuse; it must never silently become a trusted anchor.
func trustedNativeHome() (string, error) {
	return "", fmt.Errorf("native account home is not qualified on this build")
}
