//go:build !darwin && !linux

package stafflaunch

import "fmt"

func readPrivateReceipt(_, _ string) ([]byte, error) {
	return nil, fmt.Errorf("staff launch receipt inspection is unavailable on this platform")
}
