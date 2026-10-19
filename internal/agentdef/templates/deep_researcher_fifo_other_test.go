//go:build !darwin && !linux

package templates

import (
	"os"
	"testing"
)

func deepResearcherOpenOwnedFIFO(t *testing.T, _ string, _ os.FileInfo) *os.File {
	t.Helper()
	t.Skip("owned explicit nonblocking FIFO helper qualified only on darwin/linux; no platform runtime claim")
	return nil
}
