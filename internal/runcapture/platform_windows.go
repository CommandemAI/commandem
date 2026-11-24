//go:build windows

package runcapture

import (
	"errors"
	"os"
	"os/exec"
)

// Confined capture needs a kernel sandbox, POSIX ownership and process groups.
// Capture itself returns ErrCannotConfine on Windows; these stubs only let the
// package build, and every one that could grant trust fails closed.
var errUnsupported = errors.New("confined run capture is not supported on Windows")

func statDevIno(os.FileInfo) (uint64, uint64, bool) { return 0, 0, false }

func statUID(os.FileInfo) (int, bool) { return 0, false }

func openNoFollowFD(string) (int, error) { return -1, errUnsupported }

func openNoFollowFile(string) (*os.File, error) { return nil, errUnsupported }

func confineGroup(*exec.Cmd) {}

func killGroup(int) {}
