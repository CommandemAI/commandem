//go:build !darwin && !linux

package swarmmerge

import (
	"os"
	"os/exec"
	"time"
)

func guardPlatformSupported() bool             { return false }
func configureGuardProcess(cmd *exec.Cmd) bool { return false }
func terminateGuardGroup(pid int) error        { return os.ErrProcessDone }
func guardGroupState(pid int) string           { return "unsupported" }

func awaitGuardGroupAbsent(pid int, bound time.Duration) bool { return false }

func guardGroupErrno(pid int) string { return "" }
