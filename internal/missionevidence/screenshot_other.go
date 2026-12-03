//go:build !unix

package missionevidence

import "os"

func openScreenshot(path string) (*os.File, error) {
	return os.Open(path)
}
