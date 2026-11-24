//go:build windows

package workbench

import (
	"os"
	"os/exec"
)

// A POSIX owner cannot be read on Windows, so ignored-file copying fails
// closed (nothing counts as owned). Setup scripts run under sh, which a
// Windows host rarely has; the timeout then kills only the direct child.
func ownedByCurrentUser(os.FileInfo) bool { return false }

func setGroup(*exec.Cmd) {}

func killGroup(int) {}
