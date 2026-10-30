package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// This observes identity, not vendor authenticity or an atomic namespace CAS.
func snapshotCLIInstallFiles(install cliInstall) ([]os.FileInfo, error) {
	if !filepath.IsAbs(install.Path) || len(install.Command) == 0 || !filepath.IsAbs(install.Command[0]) {
		return nil, errors.New("installation identity unavailable")
	}
	manager, err := filepath.EvalSymlinks(install.Command[0])
	if err != nil {
		return nil, err
	}
	var infos []os.FileInfo
	for _, path := range []string{install.Path, manager} {
		before, err := os.Lstat(path)
		if err != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0111 == 0 {
			return nil, errors.New("installation not a regular executable")
		}
		physical, err := filepath.EvalSymlinks(path)
		if err != nil || physical != path {
			return nil, errors.New("installation identity unresolved")
		}
		infos = append(infos, before)
	}
	return infos, nil
}

func fingerprintCLIInstall(install cliInstall) (string, error) {
	current, err := snapshotCLIInstallFiles(install)
	if err != nil || len(install.identityFiles) != 2 {
		return "", errors.New("original installation identity unavailable")
	}
	var facts []any
	for i, before := range install.identityFiles {
		after := current[i]
		if !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || before.Mode() != after.Mode() {
			return "", errors.New("installation identity changed")
		}
		facts = append(facts, struct {
			Size, Modified int64
			Mode           os.FileMode
		}{before.Size(), before.ModTime().UnixNano(), before.Mode()})
	}
	facts = append(facts, install.Entry, install.Path, install.Command)
	data, err := json.Marshal(facts)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// Replacement payloads may have new inodes. The selected executable entry,
// owning manager/prefix and package/formula must still be the planned route.
func sameCLIInstallRoute(before, after cliInstall) bool {
	if before.Entry == "" || before.Entry != after.Entry || before.Method != after.Method || after.Method == "unknown" {
		return false
	}
	if before.Method == "native" {
		return filepath.Dir(before.Path) == filepath.Dir(after.Path)
	}
	if len(before.Command) != len(after.Command) {
		return false
	}
	for i, arg := range before.Command {
		if after.Command[i] != arg {
			return false
		}
	}
	return true
}
