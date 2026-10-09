//go:build windows

package lowpri

import "golang.org/x/sys/windows"

func setPriority() error {
	return windows.SetPriorityClass(windows.CurrentProcess(), windows.IDLE_PRIORITY_CLASS)
}
func DemotedForTesting() int {
	priority, _ := windows.GetPriorityClass(windows.CurrentProcess())
	if priority == windows.IDLE_PRIORITY_CLASS {
		return niceLevel
	}
	if priority == windows.BELOW_NORMAL_PRIORITY_CLASS {
		return 10
	}
	return 0
}
