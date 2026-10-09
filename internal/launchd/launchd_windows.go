//go:build windows

package launchd

import "fmt"

func servicePathFor(label string) (string, error) {
	return "", fmt.Errorf("service path for %s: not supported on Windows yet", label)
}
func installSpec(spec agentSpec, binPath string) error {
	return fmt.Errorf("install service %s: not supported on Windows yet", spec.Label)
}
func uninstallFor(label string) error {
	return fmt.Errorf("uninstall service %s: not supported on Windows yet", label)
}
func statusForLabel(label string) (bool, int, error) {
	return false, 0, fmt.Errorf("service status for %s: not supported on Windows yet", label)
}
func LogPath() (string, error) {
	return "", fmt.Errorf("service log path: not supported on Windows yet")
}
