//go:build windows

package main

import "fmt"

func notificationSurface() string { return "windows_unsupported" }
func sendNotification(projectName, reason string) error {
	return fmt.Errorf("desktop notification: not supported on Windows yet")
}
