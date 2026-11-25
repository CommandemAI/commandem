package serverteam

import (
	"errors"
	"os"
)

var errTeamStorageUnsupported = errors.New("team and account server storage is unavailable on Windows: no-follow file opens are required")

// CheckStorageSupport lets server startup refuse before preparing its data directory.
func CheckStorageSupport() error { return errTeamStorageUnsupported }

func prepareTeamStorage(string) error {
	return errTeamStorageUnsupported
}

func openTeamFile(string, int) (*os.File, error) {
	return nil, errTeamStorageUnsupported
}
