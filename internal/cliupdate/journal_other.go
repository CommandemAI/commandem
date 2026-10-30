//go:build !darwin && !linux

package cliupdate

func readMaintenanceRecord(string, string) ([]byte, error) { return nil, ErrMaintenanceUnsupported }
func writeMaintenanceRecord(string, string, []byte) error  { return ErrMaintenanceUnsupported }
