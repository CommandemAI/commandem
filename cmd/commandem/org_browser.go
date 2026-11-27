package main

import (
	"errors"
	"os/exec"
	"runtime"
)

// openInBrowser opens url in the default browser. It is used once, to show
// the person the device-confirmation page; it carries no credential.
func openInBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "linux":
		return exec.Command("xdg-open", url).Start()
	}
	return errors.New("no browser opener for " + runtime.GOOS)
}
