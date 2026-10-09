//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// The legacy scratchpad is private content, not a shared telemetry file. Pin
// its directory and final file descriptors before changing permissions or
// appending. This refuses observed aliases; it is not a sandbox against a
// process with the owner's full filesystem authority.
func appendPrivateScratchpadLine(path, line string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create private scratchpad directory: %w", err)
	}
	directory, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open private scratchpad directory without following aliases: %w", err)
	}
	defer unix.Close(directory)
	var directoryStat unix.Stat_t
	if err := unix.Fstat(directory, &directoryStat); err != nil {
		return fmt.Errorf("inspect private scratchpad directory: %w", err)
	}
	if directoryStat.Uid != uint32(os.Geteuid()) || directoryStat.Mode&0o022 != 0 {
		return errors.New("private scratchpad directory must be owner-controlled and not group/world writable")
	}

	name := filepath.Base(path)
	var preliminary unix.Stat_t
	if err := unix.Fstatat(directory, name, &preliminary, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		// Reject a known FIFO/device/alias before opening it. This is only a
		// preflight: the separately opened descriptor is validated again.
		if err := validatePrivateScratchpadTarget(preliminary, os.Geteuid()); err != nil {
			return err
		}
	} else if !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("inspect private scratchpad entry: %w", err)
	}
	flags := unix.O_APPEND | unix.O_WRONLY | unix.O_NONBLOCK | unix.O_NOFOLLOW | unix.O_CLOEXEC
	descriptor, err := unix.Openat(directory, name, flags, 0)
	if errors.Is(err, unix.ENOENT) {
		// Never replace a concurrently created entry. An exclusive create also
		// avoids following a dangling symlink during the missing-file path.
		descriptor, err = unix.Openat(directory, name, flags|unix.O_CREAT|unix.O_EXCL, 0o600)
	}
	if err != nil {
		return fmt.Errorf("open private scratchpad without following aliases: %w", err)
	}
	file := os.NewFile(uintptr(descriptor), path)
	defer file.Close()
	var opened unix.Stat_t
	if err := unix.Fstat(descriptor, &opened); err != nil {
		return fmt.Errorf("inspect opened private scratchpad: %w", err)
	}
	if err := validatePrivateScratchpadTarget(opened, os.Geteuid()); err != nil {
		return err
	}
	var named unix.Stat_t
	if err := unix.Fstatat(directory, name, &named, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("recheck private scratchpad identity: %w", err)
	}
	if named.Dev != opened.Dev || named.Ino != opened.Ino {
		return errors.New("private scratchpad target changed while opening; append refused")
	}
	if err := validatePrivateScratchpadTarget(named, os.Geteuid()); err != nil {
		return err
	}
	if err := file.Chmod(0o600); err != nil {
		return fmt.Errorf("make private scratchpad owner-only: %w", err)
	}
	// As in the original append path, no truncation/rewrite occurs. A failed
	// append may have already tightened mode but cannot erase earlier bytes.
	if _, err := file.WriteString(line + "\n"); err != nil {
		return fmt.Errorf("append private scratchpad: %w", err)
	}
	return nil
}

func validatePrivateScratchpadTarget(info unix.Stat_t, ownerUID int) error {
	if info.Mode&unix.S_IFMT != unix.S_IFREG {
		return errors.New("private scratchpad must be a regular file")
	}
	if info.Uid != uint32(ownerUID) {
		return errors.New("private scratchpad is not owned by the current user")
	}
	if info.Nlink != 1 {
		return errors.New("private scratchpad has an aliased file identity; append refused")
	}
	return nil
}
