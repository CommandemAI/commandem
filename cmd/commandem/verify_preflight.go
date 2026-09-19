package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// preflightVerifyCommand catches the unambiguous external-verifier failure
// before an unattended run spends model tokens. Arbitrary shell commands are
// intentionally left to `sh -c`: only a standalone absolute path can be
// validated without trying to interpret shell syntax. Relative paths may be
// project-local and are resolved later inside each worker worktree.
func preflightVerifyCommand(command string) error {
	command = strings.TrimSpace(command)
	if command == "" || strings.ContainsAny(command, " \t\r\n") || !filepath.IsAbs(command) {
		return nil
	}
	info, err := os.Stat(command)
	if err != nil {
		return fmt.Errorf("--verify executable %q is unavailable: %w", command, err)
	}
	if info.IsDir() {
		return fmt.Errorf("--verify executable %q is a directory", command)
	}
	if info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("--verify executable %q is not executable", command)
	}
	return nil
}
