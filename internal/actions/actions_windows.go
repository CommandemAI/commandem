//go:build windows

package actions

import "fmt"

func openInTerminalTab(tag, shellCmd string) ([]byte, error) {
	return nil, fmt.Errorf("open terminal tab %s: not supported on Windows yet", tag)
}
func openAppURL(url string) error { return fmt.Errorf("open app URL: not supported on Windows yet") }
func openTerminalApp(workingDir string) ([]byte, error) {
	return nil, fmt.Errorf("open terminal: not supported on Windows yet")
}
func openPathemApp(workingDir string) ([]byte, error) {
	return nil, fmt.Errorf("open Pathem: not supported on Windows yet")
}
func appRunning() bool { return false } // The macOS app is absent.
func execProviderSignIn(bin string, args, env []string) error {
	return fmt.Errorf("provider sign-in process replacement: not supported on Windows yet")
}
