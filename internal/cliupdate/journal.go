package cliupdate

import (
	"errors"
	"os"
	"unicode/utf8"
)

const MaxMaintenanceRecordBytes = 64 << 10

var (
	ErrMaintenanceRecordMissing = errors.Join(errors.New("CLI maintenance record is missing"), os.ErrNotExist)
	ErrMaintenanceRecordInvalid = errors.New("CLI maintenance record is invalid")
	ErrMaintenanceRecordUnknown = errors.New("CLI maintenance record state is unknown")
)

func maintenanceRecordValid(data []byte) bool {
	if len(data) == 0 || len(data) > MaxMaintenanceRecordBytes || !utf8.Valid(data) {
		return false
	}
	_, ok := activityObject(data) // one object, no duplicate top-level fields or trailing value
	return ok
}

// WriteMaintenanceRecord atomically publishes one checked receipt in the
// caller's existing private maintenance root. The caller holds its update
// lease; this function does not reacquire that lock or choose a default root.
// A failure after rename can leave the new record present but not durably
// qualified. Callers must not perform the package-manager effect on error.
func WriteMaintenanceRecord(root, agent string, data []byte) error {
	if !maintenanceAgentValid(agent) || !maintenanceRecordValid(data) {
		return ErrMaintenanceRecordInvalid
	}
	return writeMaintenanceRecord(root, "agent-"+agent+".json", data)
}

// ReadMaintenanceRecord never creates a directory or file, repairs input, or
// reads outside the injected root. Missing and unsafe/invalid evidence remain
// errors, never an invented empty successful receipt.
func ReadMaintenanceRecord(root, agent string) ([]byte, error) {
	if !maintenanceAgentValid(agent) {
		return nil, ErrMaintenanceRecordInvalid
	}
	return readMaintenanceRecord(root, "agent-"+agent+".json")
}
