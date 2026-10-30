//go:build !darwin && !linux

package cliupdate

import (
	"errors"
	"os"
)

func activityFileInfoSafe(os.FileInfo) bool { return false }

func openActivityFile(string) (*os.File, error) {
	return nil, errors.New("activity file opening is unsupported on this platform")
}
