//go:build windows

package main

import "os"

// signalPID: Windows has no SIGTERM, so both paths end the process.
func signalPID(pid int, force bool) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
