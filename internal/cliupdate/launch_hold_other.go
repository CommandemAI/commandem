//go:build !darwin && !linux

package cliupdate

func maintenanceOriginalGroupAbsent(int) bool { return false }
