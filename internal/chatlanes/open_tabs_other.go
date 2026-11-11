//go:build !darwin && !linux

package chatlanes

import (
	"errors"
	"os"
)

func openPresenceFile(string, bool) (*os.File, error) {
	return nil, errors.New("bounded no-follow presence reads unavailable on this platform")
}
func openPresenceSafe(os.FileInfo, bool) bool { return false }
