package cliupdate

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/support"
)

const maintenanceDirectory = "cli-maintenance"

// PrepareMaintenanceRoot creates only the dedicated maintenance directory; it
// never chmods or repairs an existing path. The support base may have normal
// directory permissions. The returned leaf is physical, owned, mode0700 and
// uses the same namespace for cooperating launchers and the updater.
func PrepareMaintenanceRoot(base string) (string, error) {
	if !maintenancePlatformSupported() {
		return "", ErrMaintenanceUnsupported
	}
	if base == "" || !filepath.IsAbs(base) || filepath.Clean(base) == string(filepath.Separator) {
		return "", ErrMaintenanceUnknown
	}
	base = filepath.Clean(base)
	info, err := os.Lstat(base)
	if errors.Is(err, os.ErrNotExist) {
		if os.MkdirAll(base, 0700) != nil {
			return "", ErrMaintenanceUnknown
		}
		info, err = os.Lstat(base)
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", ErrMaintenanceUnknown
	}
	physical, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", ErrMaintenanceUnknown
	}
	directory, err := os.OpenRoot(physical)
	if err != nil {
		return "", ErrMaintenanceUnknown
	}
	defer directory.Close()
	opened, err := directory.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return "", ErrMaintenanceUnknown
	}
	if err := directory.Mkdir(maintenanceDirectory, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", ErrMaintenanceUnknown
	}
	leaf, err := directory.Lstat(maintenanceDirectory)
	if err != nil || !maintenanceDirectorySafe(leaf) {
		return "", ErrMaintenanceUnknown
	}
	root := filepath.Join(physical, maintenanceDirectory)
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil || canonical != root {
		return "", ErrMaintenanceUnknown
	}
	after, err := os.Lstat(root)
	if err != nil || !maintenanceDirectorySafe(after) || !os.SameFile(leaf, after) {
		return "", ErrMaintenanceUnknown
	}
	return root, nil
}

// BeginAgentUse fences exact registered executable targets for a complete
// managed call. Callers defer release until their existing process cleanup.
// Arbitrary adapters, local/API/custom transports, detached terminal commands,
// and sign-in Exec paths are not certified by this managed-launch boundary.
func BeginAgentUse(agent string) (func(), error) {
	return beginAgentUseOnPlatform(agent, maintenancePlatformSupported())
}

func beginAgentUseOnPlatform(agent string, updaterSupported bool) (func(), error) {
	target, known := clitracking.Lookup(agent)
	if !known || target.Binary == "" {
		return func() {}, nil
	}
	if target.ID != agent {
		return nil, ErrMaintenanceUnknown
	}
	// No updater can run on this backend. Preserve existing CLI launches
	// without creating support state or claiming a maintenance fence there.
	// Direct lock/update APIs continue to refuse unsupported platforms.
	if !updaterSupported {
		return func() {}, nil
	}
	root, err := PrepareMaintenanceRoot(support.Dir())
	if err != nil {
		return nil, err
	}
	lease, err := AcquireLaunch(root, agent)
	if err != nil {
		return nil, err
	}
	if err := CheckMaintenanceLaunchHistory(root, agent); err != nil {
		_ = lease.Close()
		return nil, err
	}
	return func() { _ = lease.Close() }, nil
}
