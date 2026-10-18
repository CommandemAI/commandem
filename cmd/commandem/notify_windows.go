//go:build windows

package main

func notificationSurface() string { return "windows_unsupported" }
func sendNotification(projectName, reason string) error {
	_, err := desktopNotificationCommandFor("windows", projectName, reason)
	return err
}
