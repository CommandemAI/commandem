//go:build !darwin

package usagefleet

import (
	"errors"
	"os"
	"os/exec"
)

func startGrokPty(*exec.Cmd, uint16, uint16) (*os.File, error) {
	return nil, errors.New("reading the Grok /usage panel is only supported on macOS")
}
