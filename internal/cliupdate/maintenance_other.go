//go:build !darwin && !linux

package cliupdate

import "os"

type maintenanceHandle struct{}

func maintenancePlatformSupported() bool        { return false }
func maintenanceDirectorySafe(os.FileInfo) bool { return false }
func acquireMaintenance(string, string, bool) (*maintenanceHandle, error) {
	return nil, ErrMaintenanceUnsupported
}
func (*maintenanceHandle) check() error { return ErrMaintenanceUnsupported }
func (*maintenanceHandle) close() error { return ErrMaintenanceUnsupported }
